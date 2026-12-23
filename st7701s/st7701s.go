// Package st7701s implements a TinyGo Pixel-compatible display driver for
// ST7701S RGB/DSI panels with 3-wire 9-bit SPI initialization.
package st7701s

import (
	"time"

	"go.helvionics.tech/drivers/fbdisplay"
	"go.helvionics.tech/soc/hal"
	"tinygo.org/x/drivers"
	"tinygo.org/x/drivers/pixel"
)

// Color constrains pixel formats supported by ST7701S.
type Color = fbdisplay.Color

// Device is the default RGB565BE ST7701S display device.
type Device = DeviceOf[pixel.RGB565BE]

// Config configures the ST7701S panel and its framebuffer renderer.
type Config struct {
	fbdisplay.Config

	// InitSeq overrides the default 3-wire SPI initialization table when non-empty.
	// Format: pairs of (cmd, len) followed by len data bytes, or (delayMs, DelayFlag).
	InitSeq []byte
}

// DelayFlag marks a delay entry (delayMs, DelayFlag) inside InitSeq.
const DelayFlag = 0xFF

// DefaultInitSeq is the verified ST7701S 480x480 RGB565 panel initialization sequence.
var DefaultInitSeq = []byte{
	0x01, 0x00,
	0x78, DelayFlag,
	0xFF, 0x05, 0x77, 0x01, 0x00, 0x00, 0x10,
	0xC0, 0x02, 0x3B, 0x00,
	0xC1, 0x02, 0x0D, 0x02,
	0xC2, 0x02, 0x31, 0x05,
	0xCD, 0x01, 0x00,
	0xB0, 0x10, 0x00, 0x11, 0x18, 0x0E, 0x11, 0x06, 0x07, 0x08, 0x07, 0x22, 0x04, 0x12, 0x0F, 0xAA, 0x31, 0x18,
	0xB1, 0x10, 0x00, 0x11, 0x19, 0x0E, 0x12, 0x07, 0x08, 0x08, 0x08, 0x22, 0x04, 0x11, 0x11, 0xA9, 0x32, 0x18,
	0xFF, 0x05, 0x77, 0x01, 0x00, 0x00, 0x11,
	0xB0, 0x01, 0x60,
	0xB1, 0x01, 0x32,
	0xB2, 0x01, 0x07,
	0xB3, 0x01, 0x80,
	0xB5, 0x01, 0x49,
	0xB7, 0x01, 0x85,
	0xB8, 0x01, 0x21,
	0xC1, 0x01, 0x78,
	0xC2, 0x01, 0x78,
	0xE0, 0x03, 0x00, 0x1B, 0x02,
	0xE1, 0x0B, 0x08, 0xA0, 0x00, 0x00, 0x07, 0xA0, 0x00, 0x00, 0x00, 0x44, 0x44,
	0xE2, 0x0C, 0x11, 0x11, 0x44, 0x44, 0xED, 0xA0, 0x00, 0x00, 0xEC, 0xA0, 0x00, 0x00,
	0xE3, 0x04, 0x00, 0x00, 0x11, 0x11,
	0xE4, 0x02, 0x44, 0x44,
	0xE5, 0x10, 0x0A, 0xE9, 0xD8, 0xA0, 0x0C, 0xEB, 0xD8, 0xA0, 0x0E, 0xED, 0xD8, 0xA0, 0x10, 0xEF, 0xD8, 0xA0,
	0xE6, 0x04, 0x00, 0x00, 0x11, 0x11,
	0xE7, 0x02, 0x44, 0x44,
	0xE8, 0x10, 0x09, 0xE8, 0xD8, 0xA0, 0x0B, 0xEA, 0xD8, 0xA0, 0x0D, 0xEC, 0xD8, 0xA0, 0x0F, 0xEE, 0xD8, 0xA0,
	0xEB, 0x07, 0x02, 0x00, 0xE4, 0xE4, 0x88, 0x00, 0x40,
	0xEC, 0x02, 0x3C, 0x00,
	0xED, 0x10, 0xAB, 0x89, 0x76, 0x54, 0x02, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0x20, 0x45, 0x67, 0x98, 0xBA,
	0xFF, 0x05, 0x77, 0x01, 0x00, 0x00, 0x13,
	0xE5, 0x01, 0xE4,
	0xFF, 0x05, 0x77, 0x01, 0x00, 0x00, 0x00,
	0x3A, 0x01, 0x60,
	0x0A, DelayFlag,
	0x11, 0x00,
	0x78, DelayFlag,
	0x29, 0x00,
}

// DeviceOf is a generic ST7701S display device for pixel format T.
type DeviceOf[T Color] struct {
	fbdisplay.DeviceOf[T]
	cs  hal.OutputPin
	sck hal.OutputPin
	sda hal.OutputPin
	bl  hal.OutputPin
}

var _ drivers.Displayer = (*Device)(nil)

// New creates a new RGB565BE ST7701S display driver.
// The cs, sck, sda, and bl pins must already be configured as outputs (nil is allowed if unused).
func New(streamer hal.DSIStreamer, cs, sck, sda, bl hal.OutputPin) Device {
	return NewOf[pixel.RGB565BE](streamer, cs, sck, sda, bl)
}

// NewOf creates a new ST7701S display driver for pixel format T.
func NewOf[T Color](streamer hal.DSIStreamer, cs, sck, sda, bl hal.OutputPin) DeviceOf[T] {
	return DeviceOf[T]{
		DeviceOf: fbdisplay.NewOf[T](streamer),
		cs:       cs,
		sck:      sck,
		sda:      sda,
		bl:       bl,
	}
}

// Configure initializes the ST7701S controller over 3-wire 9-bit SPI, starts
// the framebuffer streamer, and enables the backlight.
func (d *DeviceOf[T]) Configure(cfg Config) error {
	if d.cs != nil && d.sck != nil && d.sda != nil {
		seq := cfg.InitSeq
		if len(seq) == 0 {
			seq = DefaultInitSeq
		}
		d.runInitSeq(seq)
	}
	if err := d.DeviceOf.Configure(cfg.Config); err != nil {
		return err
	}
	d.EnableBacklight(true)
	return nil
}

// EnableBacklight turns the panel backlight on or off.
func (d *DeviceOf[T]) EnableBacklight(enable bool) {
	if d.bl != nil {
		d.bl.Set(enable)
	}
}

// Sleep enters or exits ST7701S sleep mode and stops/starts video scanout.
func (d *DeviceOf[T]) Sleep(sleepEnabled bool) error {
	if sleepEnabled {
		d.sendCommand(0x10, nil) // SLPIN
		if s := d.Streamer(); s != nil {
			return s.StopVideo()
		}
		return nil
	}
	d.sendCommand(0x11, nil) // SLPOUT
	time.Sleep(120 * time.Millisecond)
	if s := d.Streamer(); s != nil {
		return s.StartVideo()
	}
	return nil
}

// InvertColors enables or disables panel color inversion.
func (d *DeviceOf[T]) InvertColors(invert bool) {
	if invert {
		d.sendCommand(0x21, nil) // INVON
	} else {
		d.sendCommand(0x20, nil) // INVOFF
	}
}

func (d *DeviceOf[T]) spiClock9Bit(data uint16) {
	for i := 8; i >= 0; i-- {
		d.sda.Set((data>>i)&1 != 0)
		time.Sleep(time.Microsecond)
		d.sck.High()
		time.Sleep(time.Microsecond)
		d.sck.Low()
	}
}

func (d *DeviceOf[T]) sendCommand(cmd uint8, data []byte) {
	if d.cs == nil || d.sck == nil || d.sda == nil {
		return
	}
	d.cs.Low()
	time.Sleep(10 * time.Microsecond)
	d.spiClock9Bit(uint16(cmd))
	for _, b := range data {
		d.spiClock9Bit(0x100 | uint16(b))
	}
	time.Sleep(10 * time.Microsecond)
	d.cs.High()
}

func (d *DeviceOf[T]) runInitSeq(seq []byte) {
	d.cs.High()
	d.sck.Low()
	d.cs.Low()
	time.Sleep(10 * time.Microsecond)

	for i := 0; i+1 < len(seq); {
		cmd := seq[i]
		length := seq[i+1]
		i += 2
		if length == DelayFlag {
			d.cs.High()
			time.Sleep(time.Duration(cmd) * time.Millisecond)
			d.cs.Low()
			time.Sleep(10 * time.Microsecond)
			continue
		}
		d.spiClock9Bit(uint16(cmd))
		for k := byte(0); k < length && i+int(k) < len(seq); k++ {
			d.spiClock9Bit(0x100 | uint16(seq[i+int(k)]))
		}
		i += int(length)
	}

	time.Sleep(10 * time.Microsecond)
	d.cs.High()
}
