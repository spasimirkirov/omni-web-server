package main

import (
	"strings"
	"testing"
)

func TestSetupAsset(t *testing.T) {
	const name = "OmniWebServer-9.0.0-Setup.exe"
	good := ghAsset{Name: name, URL: releaseFiles + "v9.0.0/" + name, Digest: "sha256:" + strings.Repeat("a", 64)}
	with := func(change func(f *ghAsset)) ghRelease {
		f := good
		change(&f)
		return ghRelease{Tag: "v9.0.0", Assets: []ghAsset{{Name: "SHA256SUMS.txt"}, f}}
	}
	if got := setupAsset(with(func(*ghAsset) {})); got != good {
		t.Fatalf("got %+v", got)
	}
	for what, r := range map[string]ghRelease{
		"no checksum":       with(func(f *ghAsset) { f.Digest = "" }),
		"another project":   with(func(f *ghAsset) { f.URL = "https://github.com/someone/else/releases/download/v9.0.0/" + name }),
		"another version":   with(func(f *ghAsset) { f.Name = "OmniWebServer-8.0.0-Setup.exe" }),
		"still being built": {Tag: "v9.0.0"},
	} {
		if got := setupAsset(r); got != (ghAsset{}) {
			t.Errorf("%s: accepted %+v", what, got)
		}
	}
}
