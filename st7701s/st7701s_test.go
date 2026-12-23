package st7701s

import (
	"testing"

	"go.helvionics.tech/drivers/fbdisplay"
	"tinygo.org/x/drivers/pixel"
)

type mockPin struct {
	state   bool
	onRise  func()
	changes int
}

func (p *mockPin) Set(high bool) {
	prev := p.state
	p.state = high
	p.changes++
	if !prev && high && p.onRise != nil {
		p.onRise()
	}
}

func (p *mockPin) High() { p.Set(true) }
func (p *mockPin) Low()  { p.Set(false) }

type mockStreamer struct {
	started bool
	swaps   int
}

func (m *mockStreamer) SetFramebuffer([]byte) error  { return nil }
func (m *mockStreamer) StartVideo() error            { m.started = true; return nil }
func (m *mockStreamer) StopVideo() error             { m.started = false; return nil }
func (m *mockStreamer) SwapFramebuffer([]byte) error { m.swaps++; return nil }

func TestConfigureSPI9BitFramingAndBacklight(t *testing.T) {
	cs := &mockPin{}
	sck := &mockPin{}
	sda := &mockPin{}
	bl := &mockPin{}

	var words []uint16
	var curWord uint16
	bitCount := 0
	sck.onRise = func() {
		if cs.state {
			return // ignore clocks when CS is high
		}
		curWord <<= 1
		if sda.state {
			curWord |= 1
		}
		bitCount++
		if bitCount == 9 {
			words = append(words, curWord)
			curWord = 0
			bitCount = 0
		}
	}

	streamer := &mockStreamer{}
	disp := New(streamer, cs, sck, sda, bl)
	fb := make([]byte, 4*4*2)

	err := disp.Configure(Config{
		Config: fbdisplay.Config{
			Width:        4,
			Height:       4,
			Framebuffers: [][]byte{fb},
		},
		InitSeq: []byte{
			0x01, 0x00,
			0x01, DelayFlag,
			0x3A, 0x02, 0x60, 0xAB,
		},
	})
	if err != nil {
		t.Fatalf("Configure: %v", err)
	}

	want := []uint16{
		0x001, // cmd 0x01 (D/C=0)
		0x03A, // cmd 0x3A (D/C=0)
		0x160, // data 0x60 (D/C=1)
		0x1AB, // data 0xAB (D/C=1)
	}
	if len(words) != len(want) {
		t.Fatalf("captured %d SPI words (%#x), want %d (%#x)", len(words), words, len(want), want)
	}
	for i := range want {
		if words[i] != want[i] {
			t.Fatalf("word[%d] = %#03x, want %#03x", i, words[i], want[i])
		}
	}
	if !cs.state {
		t.Fatal("expected CS to be high after Configure")
	}
	if !bl.state {
		t.Fatal("expected backlight to be enabled after Configure")
	}
	if !streamer.started {
		t.Fatal("expected streamer video to be started")
	}

	// Verify pixel.Image DrawBitmap + Display work through embedded fbdisplay.DeviceOf.
	img := pixel.NewImage[pixel.RGB565BE](2, 2)
	img.FillSolidColor(pixel.NewColor[pixel.RGB565BE](255, 0, 0))
	if err := disp.DrawBitmap(0, 0, img); err != nil {
		t.Fatalf("DrawBitmap: %v", err)
	}
	if err := disp.Display(); err != nil {
		t.Fatalf("Display: %v", err)
	}
	if streamer.swaps != 1 {
		t.Fatalf("expected 1 swap, got %d", streamer.swaps)
	}

	// Verify InvertColors and Sleep commands.
	words = nil
	disp.InvertColors(true)
	disp.InvertColors(false)
	if err := disp.Sleep(true); err != nil {
		t.Fatalf("Sleep(true): %v", err)
	}
	if streamer.started {
		t.Fatal("expected video stopped during Sleep(true)")
	}
	wantCtrl := []uint16{0x021, 0x020, 0x010}
	if len(words) != len(wantCtrl) {
		t.Fatalf("control words = %#x, want %#x", words, wantCtrl)
	}
	for i := range wantCtrl {
		if words[i] != wantCtrl[i] {
			t.Fatalf("ctrl word[%d] = %#03x, want %#03x", i, words[i], wantCtrl[i])
		}
	}
}
