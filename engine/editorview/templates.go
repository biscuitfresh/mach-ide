package editorview

import (
	"strings"

	"mach.dev/engine/doc"
)

// LiveTemplate describes one language-scoped code snippet expanded on Tab or completion.
type LiveTemplate struct {
	Trigger     string         `json:"trigger"`
	Language    doc.LanguageID `json:"language"`
	Description string         `json:"description"`
	Body        string         `json:"body"` // contains optional `$0` final caret marker
}

var builtinTemplates = []LiveTemplate{
	// Go
	{
		Trigger:     "iferr",
		Language:    doc.LangGo,
		Description: "if err != nil { return err }",
		Body:        "if err != nil {\n\treturn $0err\n}",
	},
	{
		Trigger:     "test",
		Language:    doc.LangGo,
		Description: "Go unit test function",
		Body:        "func Test$0(t *testing.T) {\n\t\n}",
	},
	{
		Trigger:     "trun",
		Language:    doc.LangGo,
		Description: "Go subtest t.Run(...)",
		Body:        "t.Run(\"$0\", func(t *testing.T) {\n\t\n})",
	},
	{
		Trigger:     "fmtp",
		Language:    doc.LangGo,
		Description: "fmt.Printf debug print",
		Body:        "fmt.Printf(\"%+v\\n\", $0)",
	},
	// Java
	{
		Trigger:     "psvm",
		Language:    doc.LangJava,
		Description: "public static void main(String[] args)",
		Body:        "public static void main(String[] args) {\n    $0\n}",
	},
	{
		Trigger:     "sout",
		Language:    doc.LangJava,
		Description: "System.out.println(...)",
		Body:        "System.out.println($0);",
	},
	{
		Trigger:     "fori",
		Language:    doc.LangJava,
		Description: "Indexed for loop",
		Body:        "for (int i = 0; i < $0; i++) {\n    \n}",
	},
	{
		Trigger:     "test",
		Language:    doc.LangJava,
		Description: "JUnit 5 @Test method",
		Body:        "@Test\nvoid test$0() {\n    \n}",
	},
	{
		Trigger:     "tryc",
		Language:    doc.LangJava,
		Description: "try / catch block",
		Body:        "try {\n    $0\n} catch (Exception e) {\n    e.printStackTrace();\n}",
	},
	// Flutter / Dart
	{
		Trigger:     "stless",
		Language:    doc.LangDart,
		Description: "Flutter StatelessWidget",
		Body:        "class $0MyWidget extends StatelessWidget {\n  const MyWidget({super.key});\n\n  @override\n  Widget build(BuildContext context) {\n    return const SizedBox();\n  }\n}",
	},
	{
		Trigger:     "stful",
		Language:    doc.LangDart,
		Description: "Flutter StatefulWidget",
		Body:        "class $0MyWidget extends StatefulWidget {\n  const MyWidget({super.key});\n\n  @override\n  State<MyWidget> createState() => _MyWidgetState();\n}\n\nclass _MyWidgetState extends State<MyWidget> {\n  @override\n  Widget build(BuildContext context) {\n    return const SizedBox();\n  }\n}",
	},
	{
		Trigger:     "init",
		Language:    doc.LangDart,
		Description: "Flutter State.initState override",
		Body:        "@override\nvoid initState() {\n  super.initState();\n  $0\n}",
	},
}

// TemplatesForLanguage returns all built-in Live Templates for lang.
func TemplatesForLanguage(lang doc.LanguageID) []LiveTemplate {
	out := make([]LiveTemplate, 0)
	for _, tpl := range builtinTemplates {
		if tpl.Language == lang {
			out = append(out, tpl)
		}
	}
	return out
}

// LookupTemplate finds an exact trigger match for lang.
func LookupTemplate(lang doc.LanguageID, trigger string) (LiveTemplate, bool) {
	t := strings.TrimSpace(trigger)
	if t == "" {
		return LiveTemplate{}, false
	}
	for _, tpl := range builtinTemplates {
		if tpl.Language == lang && tpl.Trigger == t {
			return tpl, true
		}
	}
	return LiveTemplate{}, false
}

// ExpandTemplateBody indents every line after the first with baseIndent and returns
// the expanded text along with the byte offset of the final caret position (`$0`).
func ExpandTemplateBody(tpl LiveTemplate, baseIndent string) (expanded string, caretRelOffset int) {
	lines := strings.Split(tpl.Body, "\n")
	for i := 1; i < len(lines); i++ {
		lines[i] = baseIndent + lines[i]
	}
	joined := strings.Join(lines, "\n")
	if idx := strings.Index(joined, "$0"); idx >= 0 {
		return joined[:idx] + joined[idx+2:], idx
	}
	return joined, len(joined)
}
