//go:build windows

package terminal

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	procThreadAttributePseudoConsole = 0x00020016
	extendedStartupinfoPresent       = 0x00080000
	createUnicodeEnvironment         = 0x00000400
)

type ptyHandle interface {
	io.ReadWriteCloser
	Resize(cols, rows int) error
	PID() int
	Wait() (int, error)
}

var (
	kernel32DLL                 = windows.NewLazySystemDLL("kernel32.dll")
	procCreatePseudoConsole     = kernel32DLL.NewProc("CreatePseudoConsole")
	procResizePseudoConsole     = kernel32DLL.NewProc("ResizePseudoConsole")
	procClosePseudoConsole      = kernel32DLL.NewProc("ClosePseudoConsole")
	procInitProcThreadAttrList  = kernel32DLL.NewProc("InitializeProcThreadAttributeList")
	procUpdateProcThreadAttr    = kernel32DLL.NewProc("UpdateProcThreadAttribute")
	procDeleteProcThreadAttr    = kernel32DLL.NewProc("DeleteProcThreadAttributeList")
)

type startupInfoEx struct {
	StartupInfo   windows.StartupInfo
	AttributeList unsafe.Pointer
}

type conPTY struct {
	mu       sync.Mutex
	hpc      windows.Handle
	inPipe   *os.File // write to child stdin via ConPTY
	outPipe  *os.File // read child stdout/stderr from ConPTY
	hProcess windows.Handle
	hThread  windows.Handle
	pid      int
	closed   bool
}

func packCoord(cols, rows int) uintptr {
	if cols < 1 {
		cols = 80
	}
	if rows < 1 {
		rows = 24
	}
	if cols > 0x7fff {
		cols = 0x7fff
	}
	if rows > 0x7fff {
		rows = 0x7fff
	}
	return uintptr(uint32(uint16(rows))<<16 | uint32(uint16(cols)))
}

func buildWindowsCommandLine(args []string) string {
	quoted := make([]string, len(args))
	for i, a := range args {
		quoted[i] = windows.EscapeArg(a)
	}
	return strings.Join(quoted, " ")
}

func createUnicodeEnvBlock(env []string) []uint16 {
	if len(env) == 0 {
		return nil
	}
	var block []uint16
	for _, kv := range env {
		if kv == "" {
			continue
		}
		block = append(block, utf16.Encode([]rune(kv))...)
		block = append(block, 0)
	}
	block = append(block, 0)
	return block
}

func startWithPTY(cmd *exec.Cmd, cols, rows int) (ptyHandle, error) {
	if err := procCreatePseudoConsole.Find(); err != nil {
		return nil, fmt.Errorf("terminal: Windows ConPTY unavailable (requires Windows 10 1809+): %w", err)
	}

	var ptyInRead, ptyInWrite windows.Handle
	if err := windows.CreatePipe(&ptyInRead, &ptyInWrite, nil, 0); err != nil {
		return nil, fmt.Errorf("terminal: CreatePipe(in): %w", err)
	}
	var ptyOutRead, ptyOutWrite windows.Handle
	if err := windows.CreatePipe(&ptyOutRead, &ptyOutWrite, nil, 0); err != nil {
		_ = windows.CloseHandle(ptyInRead)
		_ = windows.CloseHandle(ptyInWrite)
		return nil, fmt.Errorf("terminal: CreatePipe(out): %w", err)
	}

	var hpc windows.Handle
	r1, _, _ := procCreatePseudoConsole.Call(
		packCoord(cols, rows),
		uintptr(ptyInRead),
		uintptr(ptyOutWrite),
		0,
		uintptr(unsafe.Pointer(&hpc)),
	)
	if r1 != 0 {
		_ = windows.CloseHandle(ptyInRead)
		_ = windows.CloseHandle(ptyOutWrite)
		_ = windows.CloseHandle(ptyInWrite)
		_ = windows.CloseHandle(ptyOutRead)
		return nil, fmt.Errorf("terminal: CreatePseudoConsole HRESULT=0x%x", uint32(r1))
	}

	cleanupOnError := func() {
		_, _, _ = procClosePseudoConsole.Call(uintptr(hpc))
		_ = windows.CloseHandle(ptyInRead)
		_ = windows.CloseHandle(ptyOutWrite)
		_ = windows.CloseHandle(ptyInWrite)
		_ = windows.CloseHandle(ptyOutRead)
	}

	// Allocate and initialize PROC_THREAD_ATTRIBUTE_LIST with 1 attribute (ConPTY).
	var attrSize uintptr
	_, _, _ = procInitProcThreadAttrList.Call(0, 1, 0, uintptr(unsafe.Pointer(&attrSize)))
	if attrSize == 0 {
		cleanupOnError()
		return nil, errors.New("terminal: InitializeProcThreadAttributeList returned size 0")
	}
	attrBuf := make([]byte, attrSize)
	attrPtr := unsafe.Pointer(&attrBuf[0])
	ok, _, lastErr := procInitProcThreadAttrList.Call(
		uintptr(attrPtr),
		1,
		0,
		uintptr(unsafe.Pointer(&attrSize)),
	)
	if ok == 0 {
		cleanupOnError()
		return nil, fmt.Errorf("terminal: InitializeProcThreadAttributeList: %w", lastErr)
	}
	defer func() {
		_, _, _ = procDeleteProcThreadAttr.Call(uintptr(attrPtr))
		runtime.KeepAlive(attrBuf)
	}()

	ok, _, lastErr = procUpdateProcThreadAttr.Call(
		uintptr(attrPtr),
		0,
		procThreadAttributePseudoConsole,
		uintptr(hpc),
		unsafe.Sizeof(hpc),
		0,
		0,
	)
	if ok == 0 {
		cleanupOnError()
		return nil, fmt.Errorf("terminal: UpdateProcThreadAttribute(PSEUDOCONSOLE): %w", lastErr)
	}

	var siEx startupInfoEx
	siEx.StartupInfo.Cb = uint32(unsafe.Sizeof(siEx))
	// Setting STARTF_USESTDHANDLES with zeroed StdInput/StdOutput/StdErr prevents
	// CreateProcess from copying the parent's redirected pipes (e.g. from go test
	// or a daemon launcher) into the child PEB, so the child binds stdio to ConPTY.
	siEx.StartupInfo.Flags = windows.STARTF_USESTDHANDLES
	siEx.AttributeList = attrPtr

	cmdLineStr := buildWindowsCommandLine(cmd.Args)
	cmdLinePtr, err := windows.UTF16PtrFromString(cmdLineStr)
	if err != nil {
		cleanupOnError()
		return nil, err
	}

	var dirPtr *uint16
	if strings.TrimSpace(cmd.Dir) != "" {
		dirPtr, err = windows.UTF16PtrFromString(cmd.Dir)
		if err != nil {
			cleanupOnError()
			return nil, err
		}
	}

	flags := uint32(extendedStartupinfoPresent)
	var envPtr *uint16
	envBlock := createUnicodeEnvBlock(cmd.Env)
	if len(envBlock) > 0 {
		flags |= createUnicodeEnvironment
		envPtr = &envBlock[0]
	}

	var pi windows.ProcessInformation
	err = windows.CreateProcess(
		nil,
		cmdLinePtr,
		nil,
		nil,
		false,
		flags,
		envPtr,
		dirPtr,
		&siEx.StartupInfo,
		&pi,
	)
	runtime.KeepAlive(attrBuf)
	runtime.KeepAlive(envBlock)
	if err != nil {
		cleanupOnError()
		return nil, fmt.Errorf("terminal: CreateProcess(ConPTY): %w", err)
	}

	// Close the ConPTY-side pipe ends now that the child is attached so EOF propagates cleanly on exit.
	_ = windows.CloseHandle(ptyInRead)
	_ = windows.CloseHandle(ptyOutWrite)

	return &conPTY{
		hpc:      hpc,
		inPipe:   os.NewFile(uintptr(ptyInWrite), "conpty-in"),
		outPipe:  os.NewFile(uintptr(ptyOutRead), "conpty-out"),
		hProcess: pi.Process,
		hThread:  pi.Thread,
		pid:      int(pi.ProcessId),
	}, nil
}

func (c *conPTY) Read(p []byte) (int, error)  { return c.outPipe.Read(p) }
func (c *conPTY) Write(p []byte) (int, error) { return c.inPipe.Write(p) }
func (c *conPTY) PID() int                    { return c.pid }

func (c *conPTY) Resize(cols, rows int) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed || c.hpc == 0 {
		return errors.New("terminal: ConPTY closed")
	}
	r1, _, _ := procResizePseudoConsole.Call(uintptr(c.hpc), packCoord(cols, rows))
	if r1 != 0 {
		return fmt.Errorf("terminal: ResizePseudoConsole HRESULT=0x%x", uint32(r1))
	}
	return nil
}

func (c *conPTY) Wait() (int, error) {
	_, err := windows.WaitForSingleObject(c.hProcess, windows.INFINITE)
	if err != nil {
		return -1, err
	}
	var code uint32
	if err := windows.GetExitCodeProcess(c.hProcess, &code); err != nil {
		return -1, err
	}
	return int(code), nil
}

func (c *conPTY) Close() error {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return nil
	}
	c.closed = true
	hpc := c.hpc
	c.hpc = 0
	hProc := c.hProcess
	c.hProcess = 0
	hThread := c.hThread
	c.hThread = 0
	c.mu.Unlock()

	if hpc != 0 {
		_, _, _ = procClosePseudoConsole.Call(uintptr(hpc))
	}
	if c.inPipe != nil {
		_ = c.inPipe.Close()
	}
	if c.outPipe != nil {
		_ = c.outPipe.Close()
	}
	if hProc != 0 {
		_ = windows.TerminateProcess(hProc, 1)
		_ = windows.CloseHandle(hProc)
	}
	if hThread != 0 {
		_ = windows.CloseHandle(hThread)
	}
	return nil
}
