package fbdisplay

import (
	"bytes"
	"image/color"
	"testing"

	"go.helvionics.tech/soc/hal"
	"tinygo.org/x/drivers"
	"tinygo.org/x/drivers/pixel"
)

type mockStreamer struct {
	currentFB []byte
	swaps     [][]byte
	started   bool
}

func (m *mockStreamer) SetFramebuffer(fb []byte) error {
	m.currentFB = fb
	return nil
}

func (m *mockStreamer) StartVideo() error {
	m.started = true
	return nil
}

func (m *mockStreamer) StopVideo() error {
	m.started = false
	return nil
}

func (m *mockStreamer) SwapFramebuffer(next []byte) error {
	m.currentFB = next
	m.swaps = append(m.swaps, next)
	return nil
}

var _ hal.DSIStreamer = (*mockStreamer)(nil)

func TestConfigureValidation(t *testing.T) {
	d := New(&mockStreamer{})

	if err := d.Configure(Config{Width: 0, Height: 4, Framebuffers: [][]byte{make([]byte, 32)}}); err != ErrInvalidDimensions {
		t.Fatalf("expected ErrInvalidDimensions, got %v", err)
	}
	if err := d.Configure(Config{Width: 4, Height: 4}); err != ErrInvalidFramebuffer {
		t.Fatalf("expected ErrInvalidFramebuffer for empty fbs, got %v", err)
	}
	if err := d.Configure(Config{
		Width:        4,
		Height:       4,
		Framebuffers: [][]byte{make([]byte, 32), make([]byte, 32), make([]byte, 32)},
	}); err != ErrInvalidFramebuffer {
		t.Fatalf("expected ErrInvalidFramebuffer for >2 fbs, got %v", err)
	}
	if err := d.Configure(Config{Width: 4, Height: 4, Framebuffers: [][]byte{make([]byte, 10)}}); err != ErrInvalidFramebuffer {
		t.Fatalf("expected ErrInvalidFramebuffer for undersized fb, got %v", err)
	}
}

func TestSingleBufferRGB565BE(t *testing.T) {
	s := &mockStreamer{}
	fb := make([]byte, 4*3*2)
	d := New(s)
	if err := d.Configure(Config{
		Width:        4,
		Height:       3,
		Framebuffers: [][]byte{fb},
	}); err != nil {
		t.Fatalf("Configure: %v", err)
	}
	if !s.started {
		t.Fatal("expected streamer to be started")
	}

	red := color.RGBA{R: 255, G: 0, B: 0, A: 255}
	d.SetPixel(1, 2, red)

	want := pixel.NewColor[pixel.RGB565BE](255, 0, 0)
	off := (2*4 + 1) * 2
	if fb[off] != byte(want) || fb[off+1] != byte(want>>8) {
		t.Fatalf("pixel (1,2) = [%#02x %#02x], want [%#02x %#02x]", fb[off], fb[off+1], byte(want), byte(want>>8))
	}

	if err := d.Display(); err != nil {
		t.Fatalf("Display: %v", err)
	}
	if len(s.swaps) != 1 || &s.swaps[0][0] != &fb[0] {
		t.Fatalf("expected single-buffer Display to flush fb[0]")
	}
}

type littleEndianStreamer struct{ mockStreamer }

func (*littleEndianStreamer) LittleEndianPixels() bool { return true }

func TestLittleEndianStreamer(t *testing.T) {
	red := color.RGBA{R: 255, A: 255}

	fb565 := make([]byte, 4*3*2)
	d := New(&littleEndianStreamer{})
	if err := d.Configure(Config{Width: 4, Height: 3, Framebuffers: [][]byte{fb565}}); err != nil {
		t.Fatalf("Configure RGB565: %v", err)
	}
	d.SetPixel(1, 2, red)
	if got := fb565[18:20]; !bytes.Equal(got, []byte{0x00, 0xF8}) {
		t.Errorf("RGB565 SetPixel red = %#x, want 0x00f8", got)
	}
	img := pixel.NewImage[pixel.RGB565BE](3, 1)
	img.Set(0, 0, pixel.NewColor[pixel.RGB565BE](0, 0, 255))
	img.Set(1, 0, pixel.NewColor[pixel.RGB565BE](255, 0, 0))
	img.Set(2, 0, pixel.NewColor[pixel.RGB565BE](0, 255, 0))
	if err := d.DrawBitmap(0, 0, img); err != nil {
		t.Fatalf("DrawBitmap RGB565: %v", err)
	}
	if got := fb565[:6]; !bytes.Equal(got, []byte{0x1F, 0x00, 0x00, 0xF8, 0xE0, 0x07}) {
		t.Errorf("RGB565 DrawBitmap = %#x, want 0x1f0000f8e007", got)
	}

	fb888 := make([]byte, 4*3*3)
	d888 := NewOf[pixel.RGB888](&littleEndianStreamer{})
	if err := d888.Configure(Config{Width: 4, Height: 3, Framebuffers: [][]byte{fb888}}); err != nil {
		t.Fatalf("Configure RGB888: %v", err)
	}
	d888.SetPixel(0, 1, color.RGBA{R: 1, G: 2, B: 3, A: 255})
	if got := fb888[12:15]; !bytes.Equal(got, []byte{3, 2, 1}) {
		t.Errorf("RGB888 SetPixel = %v, want [3 2 1]", got)
	}
	img888 := pixel.NewImage[pixel.RGB888](2, 1)
	img888.Set(0, 0, pixel.NewColor[pixel.RGB888](1, 2, 3))
	img888.Set(1, 0, pixel.NewColor[pixel.RGB888](4, 5, 6))
	if err := d888.DrawBitmap(0, 0, img888); err != nil {
		t.Fatalf("DrawBitmap RGB888: %v", err)
	}
	if got := fb888[:6]; !bytes.Equal(got, []byte{3, 2, 1, 6, 5, 4}) {
		t.Errorf("RGB888 DrawBitmap = %v, want [3 2 1 6 5 4]", got)
	}
}

func TestDoubleBufferSwapAndCopyOnSwap(t *testing.T) {
	s := &mockStreamer{}
	fb0 := make([]byte, 4*4*2)
	fb1 := make([]byte, 4*4*2)
	d := New(s)
	if err := d.Configure(Config{
		Width:        4,
		Height:       4,
		Framebuffers: [][]byte{fb0, fb1},
		CopyOnSwap:   true,
	}); err != nil {
		t.Fatalf("Configure: %v", err)
	}

	// Initially fb0 is front, fb1 is back.
	if &s.currentFB[0] != &fb0[0] {
		t.Fatal("expected fb0 to be initial front buffer")
	}

	green := color.RGBA{R: 0, G: 255, B: 0, A: 255}
	d.SetPixel(0, 0, green)
	if fb0[0] != 0 || fb0[1] != 0 {
		t.Fatal("front buffer fb0 should not be modified before Display")
	}
	if fb1[0] == 0 && fb1[1] == 0 {
		t.Fatal("back buffer fb1 should contain drawn pixel")
	}

	if err := d.Display(); err != nil {
		t.Fatalf("Display: %v", err)
	}
	if len(s.swaps) != 1 || &s.swaps[0][0] != &fb1[0] {
		t.Fatal("expected first swap to present fb1")
	}
	// CopyOnSwap should have copied fb1 into fb0 (new back buffer).
	if fb0[0] != fb1[0] || fb0[1] != fb1[1] {
		t.Fatal("expected CopyOnSwap to copy presented buffer to next back buffer")
	}
}

func TestDrawBitmapAndRotations(t *testing.T) {
	fb := make([]byte, 4*2*2)
	d := New(nil)
	if err := d.Configure(Config{
		Width:        4,
		Height:       2,
		Framebuffers: [][]byte{fb},
	}); err != nil {
		t.Fatalf("Configure: %v", err)
	}

	// Rotation0 fast path: blit a 2x2 image at (1, 0).
	img := pixel.NewImage[pixel.RGB565BE](2, 2)
	c00 := pixel.NewColor[pixel.RGB565BE](255, 0, 0)
	c10 := pixel.NewColor[pixel.RGB565BE](0, 255, 0)
	c01 := pixel.NewColor[pixel.RGB565BE](0, 0, 255)
	c11 := pixel.NewColor[pixel.RGB565BE](255, 255, 255)
	img.Set(0, 0, c00)
	img.Set(1, 0, c10)
	img.Set(0, 1, c01)
	img.Set(1, 1, c11)

	if err := d.DrawBitmap(1, 0, img); err != nil {
		t.Fatalf("DrawBitmap: %v", err)
	}

	checkPixel := func(px, py int, want pixel.RGB565BE) {
		t.Helper()
		off := (py*4 + px) * 2
		if fb[off] != byte(want) || fb[off+1] != byte(want>>8) {
			t.Fatalf("fb(%d,%d) = [%#02x %#02x], want [%#02x %#02x]", px, py, fb[off], fb[off+1], byte(want), byte(want>>8))
		}
	}
	checkPixel(1, 0, c00)
	checkPixel(2, 0, c10)
	checkPixel(1, 1, c01)
	checkPixel(2, 1, c11)

	// Out-of-bounds DrawBitmap must fail.
	if err := d.DrawBitmap(3, 0, img); err != ErrOutOfBounds {
		t.Fatalf("expected ErrOutOfBounds, got %v", err)
	}

	// Rotation90 swaps logical dimensions: 4x2 physical -> 2x4 logical.
	_ = d.SetRotation(drivers.Rotation90)
	w, h := d.Size()
	if w != 2 || h != 4 {
		t.Fatalf("Size at Rotation90 = (%d,%d), want (2,4)", w, h)
	}
	clear(fb)
	d.SetPixel(0, 0, color.RGBA{R: 255, G: 0, B: 0, A: 255})
	// mapCoord(0, 0) at Rotation90 -> (width-1-0, 0) = (3, 0)
	checkPixel(3, 0, c00)
}

func TestRGB888AndFillRectangle(t *testing.T) {
	fb := make([]byte, 3*3*3)
	d := NewOf[pixel.RGB888](nil)
	if err := d.Configure(Config{
		Width:        3,
		Height:       3,
		Framebuffers: [][]byte{fb},
	}); err != nil {
		t.Fatalf("Configure: %v", err)
	}

	if err := d.FillRectangle(1, 1, 2, 2, color.RGBA{R: 0x12, G: 0x34, B: 0x56, A: 0xFF}); err != nil {
		t.Fatalf("FillRectangle: %v", err)
	}
	for y := 1; y < 3; y++ {
		for x := 1; x < 3; x++ {
			off := (y*3 + x) * 3
			if fb[off] != 0x12 || fb[off+1] != 0x34 || fb[off+2] != 0x56 {
				t.Fatalf("RGB888(%d,%d) = %x, want 123456", x, y, fb[off:off+3])
			}
		}
	}
	if err := d.FillRectangleWithBuffer(0, 0, 2, 1, []color.RGBA{{R: 1}}); err != ErrBufferSizeMismatch {
		t.Fatalf("expected ErrBufferSizeMismatch, got %v", err)
	}
}

func TestCopyWords(t *testing.T) {
	src := make([]byte, 64)
	for i := range src {
		src[i] = byte(i + 1)
	}
	for srcOff := range 4 {
		for dstOff := range 4 {
			for n := range 40 {
				dst := make([]byte, 64)
				copyWords(dst[dstOff:dstOff+n], src[srcOff:srcOff+n])

				want := make([]byte, 64)
				copy(want[dstOff:], src[srcOff:srcOff+n])
				if string(dst) != string(want) {
					t.Fatalf("src offset %d, dst offset %d, length %d: got %v, want %v", srcOff, dstOff, n, dst, want)
				}
			}
		}
	}
}
