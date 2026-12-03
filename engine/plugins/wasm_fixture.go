package plugins

// EncodeStaticPluginWasm assembles a valid zero-import WebAssembly 1.0 module
// implementing Mach Plug-in ABI v1 (`memory`, `mach_alloc`, `mach_manifest`, `mach_run`)
// that returns manifestJSON from `mach_manifest` and outputJSON from `mach_run`.
// Used for clean-room deterministic tests and built-in reference plug-ins.
func EncodeStaticPluginWasm(manifestJSON, outputJSON []byte) []byte {
	return buildTestWasmModule(wasmBuildOpts{
		manifestJSON: manifestJSON,
		outputJSON:   outputJSON,
		runMode:      wasmRunStatic,
	})
}

type wasmRunMode int

const (
	wasmRunStatic wasmRunMode = iota
	wasmRunInfiniteLoop
	wasmRunOOMGrow
)

type wasmBuildOpts struct {
	manifestJSON   []byte
	outputJSON     []byte
	includeHostImp bool
	runMode        wasmRunMode
}

func appendULEB(b []byte, v uint32) []byte {
	for {
		c := byte(v & 0x7f)
		v >>= 7
		if v != 0 {
			c |= 0x80
		}
		b = append(b, c)
		if v == 0 {
			break
		}
	}
	return b
}

func appendSLEB64(b []byte, v int64) []byte {
	for {
		c := byte(v & 0x7f)
		v >>= 7
		done := (v == 0 && (c&0x40) == 0) || (v == -1 && (c&0x40) != 0)
		if !done {
			c |= 0x80
		}
		b = append(b, c)
		if done {
			break
		}
	}
	return b
}

func appendSection(mod []byte, secID byte, payload []byte) []byte {
	mod = append(mod, secID)
	mod = appendULEB(mod, uint32(len(payload)))
	return append(mod, payload...)
}

func appendName(b []byte, s string) []byte {
	b = appendULEB(b, uint32(len(s)))
	return append(b, s...)
}

func buildTestWasmModule(opts wasmBuildOpts) []byte {
	const (
		manifestOffset = uint32(1024)
		outputOffset   = uint32(2048)
		allocOffset    = uint32(8192)
	)
	manifestPacked := (int64(manifestOffset) << 32) | int64(len(opts.manifestJSON))
	outputPacked := (int64(outputOffset) << 32) | int64(len(opts.outputJSON))

	// Magic + version 1
	mod := []byte{0x00, 0x61, 0x73, 0x6d, 0x01, 0x00, 0x00, 0x00}

	// Type section (id=1):
	// type 0: () -> (i64)           [mach_manifest]
	// type 1: (i32, i32) -> (i64)   [mach_run]
	// type 2: (i32) -> (i32)        [mach_alloc]
	// type 3: () -> ()              [optional hostile host import]
	var typeSec []byte
	typeSec = appendULEB(typeSec, 4)
	typeSec = append(typeSec, 0x60, 0x00, 0x01, 0x7e)             // () -> i64
	typeSec = append(typeSec, 0x60, 0x02, 0x7f, 0x7f, 0x01, 0x7e) // (i32, i32) -> i64
	typeSec = append(typeSec, 0x60, 0x01, 0x7f, 0x01, 0x7f)       // (i32) -> i32
	typeSec = append(typeSec, 0x60, 0x00, 0x00)                   // () -> ()
	mod = appendSection(mod, 1, typeSec)

	fnOffset := uint32(0)
	if opts.includeHostImp {
		// Import section (id=2): import "wasi_snapshot_preview1" "fd_write" (func (type 3))
		var impSec []byte
		impSec = appendULEB(impSec, 1)
		impSec = appendName(impSec, "wasi_snapshot_preview1")
		impSec = appendName(impSec, "fd_write")
		impSec = append(impSec, 0x00) // func import
		impSec = appendULEB(impSec, 3)
		mod = appendSection(mod, 2, impSec)
		fnOffset = 1
	}

	// Function section (id=3): 3 defined functions (types 0, 1, 2)
	var funcSec []byte
	funcSec = appendULEB(funcSec, 3)
	funcSec = appendULEB(funcSec, 0)
	funcSec = appendULEB(funcSec, 1)
	funcSec = appendULEB(funcSec, 2)
	mod = appendSection(mod, 3, funcSec)

	// Memory section (id=5): 1 linear memory, min 1 page (64 KiB)
	var memSec []byte
	memSec = appendULEB(memSec, 1)
	memSec = append(memSec, 0x00) // limits: min only
	memSec = appendULEB(memSec, 1)
	mod = appendSection(mod, 5, memSec)

	// Export section (id=7): memory, mach_manifest, mach_run, mach_alloc
	var expSec []byte
	expSec = appendULEB(expSec, 4)
	expSec = appendName(expSec, "memory")
	expSec = append(expSec, 0x02) // memory export
	expSec = appendULEB(expSec, 0)

	expSec = appendName(expSec, "mach_manifest")
	expSec = append(expSec, 0x00) // func export
	expSec = appendULEB(expSec, fnOffset+0)

	expSec = appendName(expSec, "mach_run")
	expSec = append(expSec, 0x00)
	expSec = appendULEB(expSec, fnOffset+1)

	expSec = appendName(expSec, "mach_alloc")
	expSec = append(expSec, 0x00)
	expSec = appendULEB(expSec, fnOffset+2)
	mod = appendSection(mod, 7, expSec)

	// Code section (id=10)
	// Body 0: mach_manifest -> i64.const manifestPacked; end
	var body0 []byte
	body0 = append(body0, 0x00) // 0 locals
	body0 = append(body0, 0x42) // i64.const
	body0 = appendSLEB64(body0, manifestPacked)
	body0 = append(body0, 0x0b) // end

	// Body 1: mach_run
	var body1 []byte
	body1 = append(body1, 0x00) // 0 locals
	switch opts.runMode {
	case wasmRunInfiniteLoop:
		// loop (blocktype empty) br 0 end; i64.const 0; end
		body1 = append(body1, 0x03, 0x40, 0x0c, 0x00, 0x0b)
		body1 = append(body1, 0x42, 0x00, 0x0b)
	case wasmRunOOMGrow:
		// Attempt to grow memory by 5000 pages (320 MiB > 1 MiB/256 MiB cap).
		// If memory.grow returns -1, execute unreachable trap so OOM fails visibly!
		// i32.const 5000; memory.grow 0; i32.const -1; i32.eq; if (empty) unreachable end; i64.const 0; end
		body1 = append(body1, 0x41)
		body1 = appendSLEB64(body1, 5000)
		body1 = append(body1, 0x40, 0x00) // memory.grow 0
		body1 = append(body1, 0x41, 0x7f) // i32.const -1
		body1 = append(body1, 0x46)       // i32.eq
		body1 = append(body1, 0x04, 0x40) // if (empty)
		body1 = append(body1, 0x00)       // unreachable
		body1 = append(body1, 0x0b)       // end if
		body1 = append(body1, 0x42, 0x00) // i64.const 0
		body1 = append(body1, 0x0b)       // end func
	default:
		body1 = append(body1, 0x42) // i64.const
		body1 = appendSLEB64(body1, outputPacked)
		body1 = append(body1, 0x0b) // end
	}

	// Body 2: mach_alloc -> i32.const allocOffset; end
	var body2 []byte
	body2 = append(body2, 0x00)
	body2 = append(body2, 0x41) // i32.const
	body2 = appendSLEB64(body2, int64(allocOffset))
	body2 = append(body2, 0x0b)

	var codeSec []byte
	codeSec = appendULEB(codeSec, 3)
	for _, b := range [][]byte{body0, body1, body2} {
		codeSec = appendULEB(codeSec, uint32(len(b)))
		codeSec = append(codeSec, b...)
	}
	mod = appendSection(mod, 10, codeSec)

	// Data section (id=11): place manifestJSON at 1024 and outputJSON at 2048
	var dataSec []byte
	dataSec = appendULEB(dataSec, 2)
	// segment 0: memory 0, i32.const manifestOffset, end, bytes
	dataSec = append(dataSec, 0x00, 0x41)
	dataSec = appendSLEB64(dataSec, int64(manifestOffset))
	dataSec = append(dataSec, 0x0b)
	dataSec = appendULEB(dataSec, uint32(len(opts.manifestJSON)))
	dataSec = append(dataSec, opts.manifestJSON...)
	// segment 1: memory 0, i32.const outputOffset, end, bytes
	dataSec = append(dataSec, 0x00, 0x41)
	dataSec = appendSLEB64(dataSec, int64(outputOffset))
	dataSec = append(dataSec, 0x0b)
	dataSec = appendULEB(dataSec, uint32(len(opts.outputJSON)))
	dataSec = append(dataSec, opts.outputJSON...)
	mod = appendSection(mod, 11, dataSec)

	return mod
}
