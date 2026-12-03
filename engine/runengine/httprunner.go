package runengine

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

// HTTPRequestSpec is one parsed request block inside an IntelliJ-style `.http` file.
type HTTPRequestSpec struct {
	Index   int               `json:"index"`
	Name    string            `json:"name,omitempty"`
	Method  string            `json:"method"`
	URL     string            `json:"url"`
	Headers map[string]string `json:"headers,omitempty"`
	Body    string            `json:"body,omitempty"`
	Line    int               `json:"line"` // 1-based line in .http file
}

// HTTPResponse holds the structured result of executing an HTTPRequestSpec.
type HTTPResponse struct {
	Request    HTTPRequestSpec   `json:"request"`
	StatusCode int               `json:"statusCode"`
	Status     string            `json:"status"`
	DurationMs float64           `json:"durationMs"`
	Headers    map[string]string `json:"headers"`
	Body       string            `json:"body"`
	Truncated  bool              `json:"truncated,omitempty"`
}

var (
	httpVarDeclRe = regexp.MustCompile(`^\s*@([A-Za-z_][A-Za-z0-9_-]*)\s*=\s*(.+?)\s*$`)
	httpVarUseRe  = regexp.MustCompile(`\{\{\s*([A-Za-z_][A-Za-z0-9_-]*)\s*\}\}`)
	httpReqLineRe = regexp.MustCompile(`^(GET|POST|PUT|PATCH|DELETE|HEAD|OPTIONS)\s+(\S+)(?:\s+HTTP/\S+)?\s*$`)
)

// ParseHTTPRequests parses an IntelliJ/REST `.http` file into ordered HTTPRequestSpecs,
// supporting `###` delimiters, `@var = value` declarations, and `{{var}}` overrides.
func ParseHTTPRequests(source string, overrides map[string]string) []HTTPRequestSpec {
	vars := make(map[string]string)
	for k, v := range overrides {
		vars[k] = v
	}

	lines := strings.Split(source, "\n")
	for _, raw := range lines {
		ln := strings.TrimSuffix(raw, "\r")
		if m := httpVarDeclRe.FindStringSubmatch(ln); m != nil {
			if _, hasOverride := overrides[m[1]]; !hasOverride {
				vars[m[1]] = m[2]
			}
		}
	}

	interpolate := func(s string) string {
		return httpVarUseRe.ReplaceAllStringFunc(s, func(match string) string {
			sub := httpVarUseRe.FindStringSubmatch(match)
			if len(sub) >= 2 {
				if val, ok := vars[sub[1]]; ok {
					return val
				}
			}
			return match
		})
	}

	var specs []HTTPRequestSpec
	var cur *HTTPRequestSpec
	inBody := false
	var bodyLines []string
	pendingName := ""

	flush := func() {
		if cur == nil {
			return
		}
		if len(bodyLines) > 0 {
			cur.Body = interpolate(strings.TrimRight(strings.Join(bodyLines, "\n"), "\n"))
		}
		cur.Index = len(specs)
		specs = append(specs, *cur)
		cur = nil
		inBody = false
		bodyLines = nil
	}

	for i, raw := range lines {
		ln := strings.TrimSuffix(raw, "\r")
		trimmed := strings.TrimSpace(ln)
		if strings.HasPrefix(trimmed, "###") {
			flush()
			pendingName = strings.TrimSpace(strings.TrimPrefix(trimmed, "###"))
			continue
		}
		if cur == nil {
			if trimmed == "" || strings.HasPrefix(trimmed, "#") || strings.HasPrefix(trimmed, "//") || httpVarDeclRe.MatchString(ln) {
				continue
			}
			expanded := interpolate(trimmed)
			if m := httpReqLineRe.FindStringSubmatch(expanded); m != nil {
				cur = &HTTPRequestSpec{
					Name:    pendingName,
					Method:  m[1],
					URL:     m[2],
					Headers: make(map[string]string),
					Line:    i + 1,
				}
				pendingName = ""
			}
			continue
		}
		if !inBody {
			if trimmed == "" {
				inBody = true
				continue
			}
			if colon := strings.IndexByte(ln, ':'); colon > 0 {
				k := strings.TrimSpace(ln[:colon])
				v := interpolate(strings.TrimSpace(ln[colon+1:]))
				if k != "" {
					cur.Headers[k] = v
				}
			}
			continue
		}
		bodyLines = append(bodyLines, ln)
	}
	flush()
	if specs == nil {
		specs = []HTTPRequestSpec{}
	}
	return specs
}

const maxHTTPResponseBytes = 1 << 20 // 1 MiB safety cap

// ExecuteHTTPRequest sends one HTTPRequestSpec with bounded timeout and body size.
func ExecuteHTTPRequest(ctx context.Context, spec HTTPRequestSpec, timeout time.Duration) (HTTPResponse, error) {
	parsedURL, err := url.Parse(strings.TrimSpace(spec.URL))
	if err != nil || (parsedURL.Scheme != "http" && parsedURL.Scheme != "https") || parsedURL.Host == "" {
		return HTTPResponse{}, fmt.Errorf("runengine: invalid HTTP URL %q (must be http:// or https://)", spec.URL)
	}
	if timeout <= 0 || timeout > 30*time.Second {
		timeout = 10 * time.Second
	}
	reqCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	var bodyReader io.Reader
	if spec.Body != "" {
		bodyReader = strings.NewReader(spec.Body)
	}
	req, err := http.NewRequestWithContext(reqCtx, spec.Method, parsedURL.String(), bodyReader)
	if err != nil {
		return HTTPResponse{}, err
	}
	for k, v := range spec.Headers {
		req.Header.Set(k, v)
	}

	client := &http.Client{Timeout: timeout}
	start := time.Now()
	resp, err := client.Do(req)
	elapsed := time.Since(start)
	if err != nil {
		return HTTPResponse{}, err
	}
	defer resp.Body.Close()

	limited, err := io.ReadAll(io.LimitReader(resp.Body, maxHTTPResponseBytes+1))
	if err != nil {
		return HTTPResponse{}, err
	}
	truncated := false
	if len(limited) > maxHTTPResponseBytes {
		limited = limited[:maxHTTPResponseBytes]
		truncated = true
	}

	headers := make(map[string]string, len(resp.Header))
	for k, vals := range resp.Header {
		headers[k] = strings.Join(vals, ", ")
	}
	return HTTPResponse{
		Request:    spec,
		StatusCode: resp.StatusCode,
		Status:     resp.Status,
		DurationMs: float64(elapsed.Microseconds()) / 1000.0,
		Headers:    headers,
		Body:       string(limited),
		Truncated:  truncated,
	}, nil
}

// RunHTTPRequestFromSource parses source, selects requestIndex (0-based), and executes it.
func RunHTTPRequestFromSource(
	ctx context.Context,
	source string,
	requestIndex int,
	overrides map[string]string,
) (HTTPResponse, []HTTPRequestSpec, error) {
	specs := ParseHTTPRequests(source, overrides)
	if len(specs) == 0 {
		return HTTPResponse{}, specs, errors.New("runengine: no valid HTTP requests found in source")
	}
	if requestIndex < 0 || requestIndex >= len(specs) {
		return HTTPResponse{}, specs, fmt.Errorf("runengine: requestIndex %d out of range (0..%d)", requestIndex, len(specs)-1)
	}
	resp, err := ExecuteHTTPRequest(ctx, specs[requestIndex], 10*time.Second)
	return resp, specs, err
}
