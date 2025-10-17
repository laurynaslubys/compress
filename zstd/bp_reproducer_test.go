// +build amd64

package zstd

import (
	"bytes"
	"io"
	"runtime"
	"runtime/pprof"
	"testing"
)

// TestBPRegisterCorruption attempts to reproduce the BP register corruption issue
// that occurs when PGO is enabled. The assembly code in seqdec_amd64.s uses BP
// as a scratch register, which conflicts with Go's frame pointer expectations
// when memory profiling is active.
//
// To reproduce:
// 1. Build with PGO enabled: go test -c -pgo=auto -o bp_test
// 2. Run with memory profiling: GODEBUG=memprofilerate=1 ./bp_test -test.run=TestBPRegisterCorruption
func TestBPRegisterCorruption(t *testing.T) {
	// Enable memory profiling to trigger mprof.go stack walking
	runtime.MemProfileRate = 1
	defer func() {
		runtime.MemProfileRate = 512 * 1024 // restore default
	}()

	// Create a buffer to write the memory profile to
	var buf bytes.Buffer

	// Compressed data that will trigger the assembly routines
	// This should exercise the sequence decoder paths that use BP
	testData := []byte{
		0x28, 0xb5, 0x2f, 0xfd, 0x04, 0x00, 0x19, 0x00, 0x00, 0x48, 0x65, 0x6c, 0x6c, 0x6f, 0x20,
		0x57, 0x6f, 0x72, 0x6c, 0x64, 0x21, 0x20, 0x54, 0x68, 0x69, 0x73, 0x20, 0x69, 0x73, 0x20,
		0x61, 0x20, 0x74, 0x65, 0x73, 0x74, 0x2e,
	}

	// Repeatedly decode to increase chances of hitting the issue
	for i := 0; i < 1000; i++ {
		dec, err := NewReader(bytes.NewReader(testData))
		if err != nil {
			t.Logf("Iteration %d: NewReader error (expected for test data): %v", i, err)
			continue
		}

		// Try to decode - this should trigger the assembly sequence decoder
		_, _ = io.ReadAll(dec)
		dec.Close()

		// Periodically trigger memory profile collection
		// This forces runtime/mprof.go to walk the stack using BP
		if i%100 == 0 {
			if err := pprof.WriteHeapProfile(&buf); err != nil {
				t.Fatalf("Iteration %d: WriteHeapProfile failed: %v - this may indicate BP corruption", i, err)
			}
			buf.Reset()

			// Also force GC which may trigger stack walking
			runtime.GC()
		}
	}

	// Final memory profile to catch any corruption
	if err := pprof.WriteHeapProfile(&buf); err != nil {
		t.Fatalf("Final WriteHeapProfile failed: %v - this may indicate BP corruption", err)
	}

	t.Log("Test completed without crash - BP corruption may not be reproducible on this platform/build")
}

// TestBPRegisterCorruptionWithRealData uses actual compressed zstd data
// to more reliably trigger the sequence decoder assembly paths
func TestBPRegisterCorruptionWithRealData(t *testing.T) {
	// Enable aggressive memory profiling
	runtime.MemProfileRate = 1
	defer func() {
		runtime.MemProfileRate = 512 * 1024
	}()

	// Create some compressible data
	originalData := bytes.Repeat([]byte("The quick brown fox jumps over the lazy dog. "), 1000)

	// Compress it
	var compressed bytes.Buffer
	enc, err := NewWriter(&compressed)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := enc.Write(originalData); err != nil {
		t.Fatal(err)
	}
	if err := enc.Close(); err != nil {
		t.Fatal(err)
	}

	compressedData := compressed.Bytes()
	var buf bytes.Buffer

	// Repeatedly decompress while profiling
	for i := 0; i < 1000; i++ {
		dec, err := NewReader(bytes.NewReader(compressedData))
		if err != nil {
			t.Fatalf("Iteration %d: NewReader failed: %v", i, err)
		}

		decoded, err := io.ReadAll(dec)
		if err != nil {
			t.Fatalf("Iteration %d: ReadAll failed: %v", i, err)
		}
		dec.Close()

		if !bytes.Equal(decoded, originalData) {
			t.Fatalf("Iteration %d: decoded data doesn't match original", i)
		}

		// Trigger memory profiling and GC frequently
		if i%50 == 0 {
			if err := pprof.WriteHeapProfile(&buf); err != nil {
				t.Fatalf("Iteration %d: WriteHeapProfile failed: %v - BP corruption detected!", i, err)
			}
			buf.Reset()
			runtime.GC()
		}

		// Allocate some memory to increase profiling pressure
		_ = make([]byte, 1024)
	}

	// Final check
	if err := pprof.WriteHeapProfile(&buf); err != nil {
		t.Fatalf("Final WriteHeapProfile failed: %v - BP corruption detected!", err)
	}

	t.Log("Test completed successfully")
}

// BenchmarkBPCorruption is a benchmark that can be used to generate a CPU profile
// which will also exercise stack walking
func BenchmarkBPCorruption(b *testing.B) {
	runtime.MemProfileRate = 1
	defer func() {
		runtime.MemProfileRate = 512 * 1024
	}()

	originalData := bytes.Repeat([]byte("Benchmark data for BP corruption test. "), 100)

	var compressed bytes.Buffer
	enc, err := NewWriter(&compressed)
	if err != nil {
		b.Fatal(err)
	}
	if _, err := enc.Write(originalData); err != nil {
		b.Fatal(err)
	}
	if err := enc.Close(); err != nil {
		b.Fatal(err)
	}

	compressedData := compressed.Bytes()
	b.ResetTimer()

	for i := 0; i < b.N; i++ {
		dec, err := NewReader(bytes.NewReader(compressedData))
		if err != nil {
			b.Fatal(err)
		}
		_, err = io.ReadAll(dec)
		if err != nil {
			b.Fatal(err)
		}
		dec.Close()

		// Periodic profiling
		if i%100 == 0 {
			runtime.GC()
		}
	}
}