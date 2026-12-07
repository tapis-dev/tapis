package extractor

import (
	"sort"
	"testing"
)

func TestExtractSplitPageIndexNumericOrder(t *testing.T) {
	paths := []string{
		"/tmp/out/batch_10.pdf",
		"/tmp/out/batch_2.pdf",
		"/tmp/out/batch_1.pdf",
		"/tmp/out/batch_9.pdf",
		"/tmp/out/batch_11.pdf",
	}
	sort.Slice(paths, func(i, j int) bool {
		return extractSplitPageIndex(paths[i]) < extractSplitPageIndex(paths[j])
	})
	want := []string{
		"/tmp/out/batch_1.pdf",
		"/tmp/out/batch_2.pdf",
		"/tmp/out/batch_9.pdf",
		"/tmp/out/batch_10.pdf",
		"/tmp/out/batch_11.pdf",
	}
	for i := range want {
		if paths[i] != want[i] {
			t.Fatalf("mismatch at %d: got %v, want %v", i, paths, want)
		}
	}
}
