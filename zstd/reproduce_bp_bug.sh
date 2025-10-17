#!/bin/bash
# Script to reproduce the BP register corruption bug in zstd/seqdec_amd64.s
# This bug occurs when PGO (Profile-Guided Optimization) is enabled because
# the assembly code uses BP as a scratch register, corrupting the frame pointer.

set -e

echo "==================================================================="
echo "BP Register Corruption Reproducer for zstd/seqdec_amd64.s"
echo "==================================================================="
echo ""
echo "Issue: seqdec_amd64.s uses BP register as scratch register"
echo "Impact: Crashes in runtime/mprof.go when PGO is enabled"
echo "Cause: BP is the frame pointer; using it as scratch corrupts stack walks"
echo ""

# Colors for output
RED='\033[0;31m'
GREEN='\033[0;32m'
YELLOW='\033[1;33m'
NC='\033[0m' # No Color

# Check architecture
ARCH=$(go env GOARCH)
if [ "$ARCH" != "amd64" ]; then
    echo -e "${YELLOW}Warning: This bug only affects amd64. Current architecture: $ARCH${NC}"
    echo "The test will still run but may not reproduce the issue."
    echo ""
fi

# Change to the zstd directory
cd "$(dirname "$0")"

echo "Step 1: Running tests WITHOUT PGO (baseline)..."
echo "----------------------------------------------------------------------"
go test -v -run=TestBPRegisterCorruption -count=1 2>&1 | tee baseline.log
BASELINE_EXIT=$?

if [ $BASELINE_EXIT -eq 0 ]; then
    echo -e "${GREEN}✓ Baseline tests passed (expected)${NC}"
else
    echo -e "${RED}✗ Baseline tests failed (unexpected)${NC}"
    exit 1
fi

echo ""
echo "Step 2: Generating CPU profile for PGO..."
echo "----------------------------------------------------------------------"
# Run a benchmark to generate a profile
go test -bench=BenchmarkBPCorruption -benchtime=5s -cpuprofile=cpu.pprof -count=1 > /dev/null 2>&1 || true
if [ -f cpu.pprof ]; then
    echo -e "${GREEN}✓ CPU profile generated: cpu.pprof${NC}"
else
    echo -e "${YELLOW}! Could not generate CPU profile, trying alternative...${NC}"
    # Alternative: create a default.pgo even if empty
    touch default.pgo
fi

echo ""
echo "Step 3: Building test binary WITH PGO enabled..."
echo "----------------------------------------------------------------------"
if [ -f cpu.pprof ]; then
    go test -c -pgo=cpu.pprof -o bp_test_pgo 2>&1
    PGO_FILE="cpu.pprof"
else
    go test -c -pgo=auto -o bp_test_pgo 2>&1
    PGO_FILE="auto"
fi

if [ -f bp_test_pgo ]; then
    echo -e "${GREEN}✓ Test binary built with PGO ($PGO_FILE)${NC}"
else
    echo -e "${RED}✗ Failed to build test binary with PGO${NC}"
    exit 1
fi

echo ""
echo "Step 4: Running tests WITH PGO and aggressive memory profiling..."
echo "----------------------------------------------------------------------"
echo "Setting GODEBUG=memprofilerate=1 to maximize profiling..."
echo ""

# Run with memory profiling enabled
GODEBUG=memprofilerate=1 ./bp_test_pgo -test.v -test.run=TestBPRegisterCorruption -test.count=1 2>&1 | tee pgo.log
PGO_EXIT=$?

echo ""
echo "==================================================================="
echo "Results:"
echo "==================================================================="
if [ $PGO_EXIT -eq 0 ]; then
    echo -e "${YELLOW}Tests with PGO completed without crashing${NC}"
    echo ""
    echo "This could mean:"
    echo "  1. The bug is not reproducible on this specific machine/Go version"
    echo "  2. The test didn't trigger the exact code path that causes the crash"
    echo "  3. The bug has been fixed in this version"
    echo ""
    echo "The bug is known to cause crashes when:"
    echo "  - PGO is enabled (-pgo flag)"
    echo "  - Memory profiling is active (runtime/mprof.go)"
    echo "  - Stack unwinding occurs while BP is corrupted"
    echo ""
    echo "Try running on an amd64 Linux system with Go 1.21+ and PGO enabled."
else
    echo -e "${RED}✗ Tests with PGO CRASHED (bug reproduced!)${NC}"
    echo ""
    echo "This confirms the BP register corruption issue."
    echo "The crash likely occurred during stack unwinding in runtime/mprof.go"
    echo "when the frame pointer (BP) was corrupted by the assembly code."
    echo ""
    echo "See pgo.log for crash details."
fi

echo ""
echo "Locations of BP misuse in seqdec_amd64.s:"
echo "  - Lines 165-169: MOVL \$0x00000001, BP; SHLL CL, BP; ..."
echo "  - Lines 184-188: Same pattern"
echo "  - Lines 203-207: Same pattern"
echo "  - Lines 279-280: MOVQ s+0(FP), BP; ADDQ R15, 256(BP)"
echo "  - And many more instances throughout the file"
echo ""
echo "Fix: Replace BP usage with another general-purpose register (e.g., R14, R15)"
echo ""

# Cleanup
echo "Cleaning up..."
rm -f bp_test_pgo cpu.pprof default.pgo *.log

echo "Done."
exit $PGO_EXIT