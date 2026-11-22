package clipboard

import (
	"bytes"
	"testing"
)

func TestEncodeWindowsText(t *testing.T) {
	// Include a BMP character and an emoji that requires a surrogate pair.
	want := []byte{0xff, 0xfe, 0x14, 0x20, 0x3d, 0xd8, 0x04, 0xdd, 0x0a, 0x00}
	if got := encodeWindowsText("—🔄\n"); !bytes.Equal(got, want) {
		t.Fatalf("clipboard payload = % x, want % x", got, want)
	}
}
