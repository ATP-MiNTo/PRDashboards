package api

import (
	"mime"
	"testing"
)

func TestPinnedContentTypesDoNotDependOnThePlatform(t *testing.T) {
	for ext, want := range pinnedTypes {
		if got := mime.TypeByExtension(ext); got != want {
			t.Errorf("%s: %q, want %q", ext, got, want)
		}
	}
}
