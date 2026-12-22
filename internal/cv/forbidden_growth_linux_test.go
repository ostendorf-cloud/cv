// SPDX-License-Identifier: Apache-2.0

package cv

import (
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"
)

// TestForbiddenContentIsFastOnLongInput fails when forbiddenContent does work
// that grows quadratically with the input.
//
// It reads the CPU time of its own thread, not the wall clock, so time in which
// other processes or the other checks hold the cores does not count. The large
// input is 16 times the small one: linear work gives a ratio of about 16 and
// quadratic work up to 256, which leaves room for the limit on both sides. A
// ratio above the limit is measured again, because a single measurement on a
// busy machine can be off. The input fails only when every attempt is above it.
//
// The file is built on Linux only, where syscall.RUSAGE_THREAD exists.
func TestForbiddenContentIsFastOnLongInput(t *testing.T) {
	// No t.Parallel: tests running at the same time add noise to the timing, above all with
	// the race detector. The thread is locked so that its CPU time is that of this test.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	units := []string{
		"a", "a.", "1.", ":", "a:1", "0x", "a@", "a b ", "-", "_", "a-", "a_", "a.b-", "1-", "::-",
		"00:11:", `\`, "ü.", string(rune(0x200b)) + ".", string(rune(0xff0e)),
	}
	const (
		size       = 2500
		factor     = 16                    // the large input is factor times the small one
		sample     = 20 * time.Millisecond // least CPU time of one measurement
		ratioLimit = 40                    // linear is about 16, quadratic up to 256
		attempts   = 3
		bound      = 2 * time.Second // absolute bound per call, far above the measured time
	)
	// measure returns the CPU time of one call, averaged over enough calls to fill a sample.
	measure := func(in string) time.Duration {
		start := threadCPUTime(t)
		var spent time.Duration
		calls := 0
		for spent < sample {
			forbiddenContent(in)
			calls++
			spent = threadCPUTime(t) - start
		}
		return spent / time.Duration(calls)
	}
	for _, unit := range units {
		smallInput := strings.Repeat(unit, size/len([]rune(unit)))
		largeInput := strings.Repeat(unit, factor*size/len([]rune(unit)))
		for attempt := 1; ; attempt++ {
			small := measure(smallInput)
			large := measure(largeInput)
			t.Logf("%q: %d characters %s, %d characters %s", unit, size, small, factor*size, large)
			if large > bound {
				t.Fatalf("%q: %d characters took %s, want under %s", unit, factor*size, large, bound)
			}
			if large <= ratioLimit*small {
				break
			}
			if attempt == attempts {
				t.Fatalf("%q: %dx the input took %s to %s, ratio %.1f, want linear time",
					unit, factor, small, large, float64(large)/float64(small))
			}
		}
	}
}

// threadCPUTime returns the user and system CPU time of the calling thread.
func threadCPUTime(t *testing.T) time.Duration {
	t.Helper()
	var usage syscall.Rusage
	if err := syscall.Getrusage(syscall.RUSAGE_THREAD, &usage); err != nil {
		t.Fatalf("getrusage: %v", err)
	}
	return time.Duration(usage.Utime.Nano() + usage.Stime.Nano())
}
