package main

import (
	"bytes"
	"encoding/binary"
	"image/png"
	"os"
	"runtime"
	"testing"
)

// icnsPNG returns the PNG data of the entry of kind in an ICNS file.
func icnsPNG(t *testing.T, path, kind string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(data) < 8 || string(data[:4]) != "icns" || int(binary.BigEndian.Uint32(data[4:8])) != len(data) {
		t.Fatalf("%s: invalid ICNS header", path)
	}
	for offset := 8; offset < len(data); {
		if len(data)-offset < 8 {
			t.Fatalf("%s: truncated ICNS entry", path)
		}
		size := int(binary.BigEndian.Uint32(data[offset+4 : offset+8]))
		if size < 8 || size > len(data)-offset {
			t.Fatalf("%s: invalid %s entry length", path, data[offset:offset+4])
		}
		if string(data[offset:offset+4]) == kind {
			return data[offset+8 : offset+size]
		}
		offset += size
	}
	t.Fatalf("%s: missing %s representation", path, kind)
	return nil
}

// The update window draws its icon without the system's app icon mask, so on
// macOS it shows the same pixels as the bundle icon: the shared icon.png is a
// full square, which macOS masks only where it draws the icon itself.
func TestUpdateWindowIconMatchesMacOSAppIcon(t *testing.T) {
	icon := updaterIcon()
	if runtime.GOOS != "darwin" {
		if icon != nil {
			t.Fatal("the macOS icon shape must not be used on other systems")
		}
		t.Skip("only macOS draws app icons with the icon shape")
	}
	got, err := png.Decode(bytes.NewReader(icon))
	if err != nil {
		t.Fatalf("update window icon: %v", err)
	}
	want, err := png.Decode(bytes.NewReader(icnsPNG(t, "tools/macos-icon/icon.icns", "ic09")))
	if err != nil {
		t.Fatalf("bundle icon: %v", err)
	}
	if got.Bounds() != want.Bounds() {
		t.Fatalf("update window icon is %v, the bundle icon is %v", got.Bounds(), want.Bounds())
	}
	for y := want.Bounds().Min.Y; y < want.Bounds().Max.Y; y++ {
		for x := want.Bounds().Min.X; x < want.Bounds().Max.X; x++ {
			gr, gg, gb, ga := got.At(x, y).RGBA()
			wr, wg, wb, wa := want.At(x, y).RGBA()
			if gr != wr || gg != wg || gb != wb || ga != wa {
				t.Fatalf("pixel (%d,%d) differs from the bundle icon: got %d,%d,%d,%d want %d,%d,%d,%d", x, y, gr, gg, gb, ga, wr, wg, wb, wa)
			}
		}
	}
}
