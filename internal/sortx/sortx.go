// Package sortx sorts slices with the algorithms of package slices, without package slices' per-type copies of them.
//
// slices.SortFunc and slices.SortStableFunc compile a full copy of the pattern-defeating quicksort (or of the stable insertion and merge sort) for every distinct element shape that calls them, 6 to 27 KB of machine code per shape. [Func] and [Stable] run the same algorithms through one non-generic copy (zsortfunc.go, from package sort) and add two small closures per shape. The closures do not escape, so a sort allocates nothing, as slices.SortFunc does.
//
// The order they produce is the order package slices produces, ties included: package sort's func variants and package slices' CmpFunc variants come from one template (sort/gen_sort_variants.go), and cmp(a, b) < 0 is the Less of the pair. TestFuncMatchesSlicesSortFunc and TestStableMatchesSlicesSortStableFunc check that against package slices on tied data.
//
// # Cost
//
// The shared copy calls the element comparison through two indirect calls and each swap through one, where package slices calls the comparison once and swaps inline. BenchmarkFunc and BenchmarkStable measure it on xd670: above the short-slice limit a sort takes 13 to 68% more CPU than slices.SortFunc and slices.SortStableFunc (median of 10 runs; pointers and strings are the worst). Func sorts up to 12 elements and Stable up to 20 by an insertion sort that swaps elements directly; it is one shared copy for every element shape. A sort allocates nothing in both.
//
// Use sortx where the slice is short, or the path runs once per command and nobody times it. Use slices.SortFunc or slices.SortStableFunc where n can be large on a timed path (a keystroke, a frame, a session or file listing, a request body), and where a sort of the same element shape is already linked (strings, pointers and ints are): then package slices adds no code and costs no CPU. The perf-lint pattern sort-instance (automation/ci/perflint) lists every use of package slices for sorting in a package that cmd/pig links, with the reason, so a new one needs a reason in the baseline.
package sortx

import (
	"math/bits"
	"unsafe"
)

const (
	// insertionLimit is the length up to which Func sorts by insertion, as slices.SortFunc does.
	insertionLimit = 12
	// stableBlock is the block length Stable sorts by insertion before it merges, as slices.SortStableFunc does.
	stableBlock = 20
)

// insertion sorts n elements at base (each size bytes, aligned to align) by insertion sort, as package slices'
// insertionSortCmpFunc does. It is one copy for every element shape, so the short-slice path adds no per-shape code,
// and it swaps elements directly instead of calling data.Swap.
//
//go:noinline
func insertion(base unsafe.Pointer, size, align uintptr, n int, less func(i, j int) bool) {
	for i := 1; i < n; i++ {
		for j := i; j > 0 && less(j, j-1); j-- {
			swap(base, size, align, j, j-1)
		}
	}
}

// swap swaps the elements i and j of the array at base.
func swap(base unsafe.Pointer, size, align uintptr, i, j int) {
	a := unsafe.Add(base, uintptr(i)*size)
	b := unsafe.Add(base, uintptr(j)*size)
	switch {
	case align >= 8 && size%8 == 0:
		for k := uintptr(0); k < size; k += 8 {
			pa, pb := (*uint64)(unsafe.Add(a, k)), (*uint64)(unsafe.Add(b, k))
			*pa, *pb = *pb, *pa
		}
	case align >= 4 && size%4 == 0:
		for k := uintptr(0); k < size; k += 4 {
			pa, pb := (*uint32)(unsafe.Add(a, k)), (*uint32)(unsafe.Add(b, k))
			*pa, *pb = *pb, *pa
		}
	default:
		for k := range size {
			pa, pb := (*byte)(unsafe.Add(a, k)), (*byte)(unsafe.Add(b, k))
			*pa, *pb = *pb, *pa
		}
	}
}

// Func sorts s in ascending order as cmp defines it, like slices.SortFunc: not stable, and equal elements end in the order slices.SortFunc leaves them.
func Func[S ~[]E, E any](s S, cmp func(a, b E) int) {
	n := len(s)
	data := lessSwap{
		func(i, j int) bool { return cmp(s[i], s[j]) < 0 },
		func(i, j int) { s[i], s[j] = s[j], s[i] },
	}
	if n <= insertionLimit {
		insertion(unsafe.Pointer(unsafe.SliceData(s)), unsafe.Sizeof(*new(E)), unsafe.Alignof(*new(E)), n, data.Less) //nolint:gosec // G103: one shared swap over aligned elements of E, sized by unsafe.Sizeof/Alignof of E; no address leaves the slice.
		return
	}
	pdqsort_func(data, 0, n, bits.Len(uint(n)))
}

// Stable sorts s in ascending order as cmp defines it, keeping the original order of equal elements, like slices.SortStableFunc.
func Stable[S ~[]E, E any](s S, cmp func(a, b E) int) {
	n := len(s)
	data := lessSwap{
		func(i, j int) bool { return cmp(s[i], s[j]) < 0 },
		func(i, j int) { s[i], s[j] = s[j], s[i] },
	}
	if n <= stableBlock {
		insertion(unsafe.Pointer(unsafe.SliceData(s)), unsafe.Sizeof(*new(E)), unsafe.Alignof(*new(E)), n, data.Less) //nolint:gosec // G103: one shared swap over aligned elements of E, sized by unsafe.Sizeof/Alignof of E; no address leaves the slice.
		return
	}
	stable_func(data, n)
}
