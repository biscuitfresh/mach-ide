package runengine_test

import (
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"mach.dev/engine/runengine"
)

func TestM8HelperCompoundWorker(t *testing.T) {
	role := os.Getenv("MACH_M8_WORKER_ROLE")
	if role == "" {
		return
	}
	switch role {
	case "go-backend":
		fmt.Println("listening on 127.0.0.1:8080")
		fmt.Println("panic at engine/session/session.go:42:10")
	case "flutter-app":
		fmt.Println("Flutter app ready on linux")
		fmt.Println("widget built at package:mach_desktop/src/editor/code_canvas.dart:18:5")
	}
	os.Exit(0)
}

func TestM8CompoundMultiplexerRunsGoAndFlutterConcurrentlyWithStackLinks(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable: %v", err)
	}

	mux := runengine.NewMultiplexer()
	defer mux.Stop()

	_, err = mux.Start("Full Stack: Go Engine + Flutter Desktop", []runengine.ProcessSpec{
		{
			ID:     "go-backend",
			Name:   "Go Engine",
			Kind:   runengine.ConfigGoBinary,
			Binary: exe,
			Args:   []string{"-test.run=^TestM8HelperCompoundWorker$"},
			Env:    append(os.Environ(), "MACH_M8_WORKER_ROLE=go-backend"),
		},
		{
			ID:     "flutter-app",
			Name:   "Flutter Desktop",
			Kind:   runengine.ConfigFlutterApp,
			Binary: exe,
			Args:   []string{"-test.run=^TestM8HelperCompoundWorker$"},
			Env:    append(os.Environ(), "MACH_M8_WORKER_ROLE=flutter-app"),
		},
	})
	if err != nil {
		t.Fatalf("Start: %v", err)
	}

	finalStatus := mux.Wait(5 * time.Second)
	if finalStatus.Active || len(finalStatus.Processes) != 2 {
		t.Fatalf("expected 2 finished processes, got %+v", finalStatus)
	}

	logs := mux.Logs(0)
	var sawGo, sawFlutter, sawGoLink, sawDartLink bool
	for _, l := range logs {
		if l.ProcessID == "go-backend" && strings.Contains(l.Line, "listening on") {
			sawGo = true
		}
		if l.ProcessID == "flutter-app" && strings.Contains(l.Line, "Flutter app ready") {
			sawFlutter = true
		}
		for _, link := range l.StackLinks {
			if strings.HasSuffix(link.Path, "session.go") && link.Line == 42 {
				sawGoLink = true
			}
			if strings.HasSuffix(link.Path, "code_canvas.dart") && link.Line == 18 {
				sawDartLink = true
			}
		}
	}
	if !sawGo || !sawFlutter || !sawGoLink || !sawDartLink {
		t.Fatalf("expected both Go & Flutter logs and stack links: go=%v flutter=%v goLink=%v dartLink=%v", sawGo, sawFlutter, sawGoLink, sawDartLink)
	}
}
