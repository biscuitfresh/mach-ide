package langjava

import (
	"testing"

	"mach.dev/engine/vfs"
)

func TestInspectFileDiscoversMainAndJUnitTests(t *testing.T) {
	src := []byte(`package com.example.demo;

import org.junit.jupiter.api.Test;

public class Calculator {
    public static void main(String[] args) {
        System.out.println("Mach Java");
    }

    @Test
    void addsNumbers() {
    }

    @ParameterizedTest
    public void multipliesNumbers(int a) {
    }
}
`)
	targets := InspectFile(src)
	if len(targets) != 3 {
		t.Fatalf("expected 3 targets (1 main + 2 tests), got %d: %+v", len(targets), targets)
	}
	if targets[0].Kind != TargetMain || targets[0].FQN != "com.example.demo.Calculator" || targets[0].Line != 6 {
		t.Fatalf("unexpected main target: %+v", targets[0])
	}
	if targets[1].Kind != TargetTest || targets[1].Name != "addsNumbers" || targets[1].FQN != "com.example.demo.Calculator#addsNumbers" || targets[1].Line != 11 {
		t.Fatalf("unexpected first test target: %+v", targets[1])
	}
	if targets[2].Kind != TargetTest || targets[2].Name != "multipliesNumbers" || targets[2].Line != 15 {
		t.Fatalf("unexpected second test target: %+v", targets[2])
	}
}

func TestParseJavacDiagnostics(t *testing.T) {
	out := `src/main/java/App.java:14: error: cannot find symbol
  symbol:   variable foo
src/main/java/App.java:20: warning: unchecked cast
1 error
`
	diags := ParseJavacDiagnostics(out)
	if len(diags) != 2 {
		t.Fatalf("expected 2 javac diagnostics, got %d: %+v", len(diags), diags)
	}
	if diags[0].Path != "src/main/java/App.java" || diags[0].Line != 14 || diags[0].Severity != "error" {
		t.Fatalf("unexpected first diagnostic: %+v", diags[0])
	}
	if diags[1].Line != 20 || diags[1].Severity != "warning" {
		t.Fatalf("unexpected second diagnostic: %+v", diags[1])
	}
}

func TestFindDeclarationsFallback(t *testing.T) {
	mem := vfs.NewMemFS()
	_, _ = mem.WriteFileAtomic("/ws/src/Greeter.java", []byte(`package demo;
public class Greeter {
    public String greet(String name) {
        return "Hi " + name;
    }
}
`), "test")

	locs := FindDeclarations(mem, "/ws", "Greeter")
	if len(locs) != 1 || locs[0].Kind != "class" || locs[0].Line != 1 {
		t.Fatalf("expected Greeter class declaration, got %+v", locs)
	}

	mLocs := FindDeclarations(mem, "/ws", "greet")
	if len(mLocs) != 1 || mLocs[0].Kind != "method" || mLocs[0].Line != 2 {
		t.Fatalf("expected greet method declaration, got %+v", mLocs)
	}
}
