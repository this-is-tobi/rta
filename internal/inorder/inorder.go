// Package inorder sorts a slice of any element, with the algorithm in the binary once.
//
// The compiler writes a generic function out again for every shape of type it is used on,
// and slices.SortFunc is a dozen functions: every kind of row rta sorts brought its own,
// and they were near half a megabyte of the binary between them. What is sorted here is
// the places of the elements, which are of one type whatever is at them.
//
// It takes a copy of what it sorts, and less time than the library's stable sort does: a
// swap moves a number there, and not the whole of two rows.
package inorder

import "slices"

// By puts s in the order compare gives, and leaves the elements it calls equal in the
// order they came in.
func By[E any](s []E, compare func(a, b E) int) {
	at := places(len(s), func(i, j int) int { return compare(s[i], s[j]) })
	sorted := make([]E, len(s))
	for to, from := range at {
		sorted[to] = s[from]
	}
	copy(s, sorted)
}

// places is 0 to n-1 in the order compare gives the elements at them.
//
// Not a part of By, which is written out for every type.
func places(n int, compare func(i, j int) int) []int {
	at := make([]int, n)
	for i := range at {
		at[i] = i
	}
	slices.SortFunc(at, func(i, j int) int {
		if c := compare(i, j); c != 0 {
			return c
		}
		return i - j
	})
	return at
}
