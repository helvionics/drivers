// Package fbdisplay implements a TinyGo Pixel-compatible generic framebuffer
// display driver backed by hal.DSIStreamer and caller-owned framebuffers.
package fbdisplay

import (
	"errors"
	"image/color"
	"unsafe"

	"go.helvionics.tech/soc/hal"
	"tinygo.org/x/drivers"
	"tinygo.org/x/drivers/pixel"
)

var (
	ErrInvalidDimensions  = errors.New("fbdisplay: invalid display dimensions")
	ErrInvalidFramebuffer = errors.New("fbdisplay: invalid framebuffer configuration")
	ErrOutOfBounds        = errors.New("fbdisplay: rectangle coordinates outside display area")
	ErrBufferSizeMismatch = errors.New("fbdisplay: buffer length does not match rectangle size")
)

// Color constrains pixel formats supported by the framebuffer renderer.
type Color interface {
	pixel.RGB565BE | pixel.RGB888

	pixel.BaseColor
}

// Device is the default RGB565BE framebuffer display device.
type Device = DeviceOf[pixel.RGB565BE]

// Config configures a framebuffer-backed display device.
type Config struct {
	Width        int16
	Height       int16
	Rotation     drivers.Rotation
	Framebuffers [][]byte // 1 buffer (direct + flush) or 2 buffers (double-buffered VSYNC swap)
	CopyOnSwap   bool     // When double-buffered, copy front->back after swap to preserve partial draws
}

// DeviceOf is a generic framebuffer display implementing drivers.Displayer and
// tinygl's generic Display[T] interface (DrawBitmap, Size, Display, Rotation).
type DeviceOf[T Color] struct {
	streamer   hal.DSIStreamer
	width      int16
	height     int16
	rotation   drivers.Rotation
	fbs        [][]byte
	backIdx    int
	copyOnSwap bool
	reversed   bool // The streamer reads the lowest byte of a pixel first.
	started    bool
}

var _ drivers.Displayer = (*Device)(nil)

// New creates a new RGB565BE framebuffer display backed by streamer.
func New(streamer hal.DSIStreamer) Device {
	return NewOf[pixel.RGB565BE](streamer)
}

// NewOf creates a new framebuffer display for pixel format T backed by streamer.
func NewOf[T Color](streamer hal.DSIStreamer) DeviceOf[T] {
	return DeviceOf[T]{
		streamer: streamer,
	}
}

// Configure validates the framebuffers, binds the initial buffer to the
// streamer, and starts continuous video scanout.
func (d *DeviceOf[T]) Configure(cfg Config) error {
	if cfg.Width <= 0 || cfg.Height <= 0 {
		return ErrInvalidDimensions
	}
	if len(cfg.Framebuffers) == 0 || len(cfg.Framebuffers) > 2 {
		return ErrInvalidFramebuffer
	}

	bpp := bytesPerPixel[T]()
	need := int(cfg.Width) * int(cfg.Height) * bpp
	for _, fb := range cfg.Framebuffers {
		if len(fb) < need {
			return ErrInvalidFramebuffer
		}
	}

	d.width = cfg.Width
	d.height = cfg.Height
	d.rotation = cfg.Rotation
	d.fbs = make([][]byte, len(cfg.Framebuffers))
	for i, fb := range cfg.Framebuffers {
		d.fbs[i] = fb[:need]
	}
	d.backIdx = 0
	if len(d.fbs) == 2 {
		d.backIdx = 1
	}
	d.copyOnSwap = cfg.CopyOnSwap
	le, ok := d.streamer.(hal.LittleEndianStreamer)
	d.reversed = ok && le.LittleEndianPixels()

	if d.streamer != nil {
		if err := d.streamer.SetFramebuffer(d.fbs[0]); err != nil {
			return err
		}
		if err := d.streamer.StartVideo(); err != nil {
			return err
		}
		d.started = true
	}
	return nil
}

// Size returns the logical width and height taking the current rotation into account.
func (d *DeviceOf[T]) Size() (w, h int16) {
	if isTransposed(d.rotation) {
		return d.height, d.width
	}
	return d.width, d.height
}

// Rotation returns the current screen rotation.
func (d *DeviceOf[T]) Rotation() drivers.Rotation {
	return d.rotation
}

// SetRotation updates the software coordinate rotation.
func (d *DeviceOf[T]) SetRotation(r drivers.Rotation) error {
	d.rotation = r
	return nil
}

// Display flushes the active back buffer and presents it at VSYNC.
// In double-buffered mode, it advances to the other buffer (and copies front->back
// when CopyOnSwap is enabled).
func (d *DeviceOf[T]) Display() error {
	if len(d.fbs) == 0 {
		return ErrInvalidFramebuffer
	}
	presented := d.fbs[d.backIdx]
	if d.streamer != nil {
		if err := d.streamer.SwapFramebuffer(presented); err != nil {
			return err
		}
	}
	if len(d.fbs) == 2 {
		nextIdx := d.backIdx ^ 1
		if d.copyOnSwap {
			copyWords(d.fbs[nextIdx], presented)
		}
		d.backIdx = nextIdx
	}
	return nil
}

// SetPixel writes a single RGBA pixel into the active back buffer.
func (d *DeviceOf[T]) SetPixel(x, y int16, c color.RGBA) {
	w, h := d.Size()
	if x < 0 || y < 0 || x >= w || y >= h || len(d.fbs) == 0 {
		return
	}
	px, py := d.mapCoord(x, y)
	d.writeNative(px, py, pixel.NewColor[T](c.R, c.G, c.B))
}

// FillRectangle fills a rectangle at (x, y, width, height) with c.
func (d *DeviceOf[T]) FillRectangle(x, y, width, height int16, c color.RGBA) error {
	w, h := d.Size()
	if x < 0 || y < 0 || width <= 0 || height <= 0 || x+width > w || y+height > h {
		return ErrOutOfBounds
	}
	if len(d.fbs) == 0 {
		return ErrInvalidFramebuffer
	}

	col := pixel.NewColor[T](c.R, c.G, c.B)
	if d.rotation == drivers.Rotation0 {
		d.fillRectRaw(x, y, width, height, col)
		return nil
	}
	for row := range height {
		for cx := range width {
			px, py := d.mapCoord(x+cx, y+row)
			d.writeNative(px, py, col)
		}
	}
	return nil
}

// FillRectangleWithBuffer writes a flat slice of RGBA pixels into the given rectangle.
func (d *DeviceOf[T]) FillRectangleWithBuffer(x, y, width, height int16, buffer []color.RGBA) error {
	w, h := d.Size()
	if x < 0 || y < 0 || width <= 0 || height <= 0 || x+width > w || y+height > h {
		return ErrOutOfBounds
	}
	if int(width)*int(height) != len(buffer) {
		return ErrBufferSizeMismatch
	}
	if len(d.fbs) == 0 {
		return ErrInvalidFramebuffer
	}

	idx := 0
	for row := range height {
		for cx := range width {
			c := buffer[idx]
			idx++
			px, py := d.mapCoord(x+cx, y+row)
			d.writeNative(px, py, pixel.NewColor[T](c.R, c.G, c.B))
		}
	}
	return nil
}

// DrawBitmap blits a native pixel.Image[T] onto the back buffer at (x, y).
func (d *DeviceOf[T]) DrawBitmap(x, y int16, bitmap pixel.Image[T]) error {
	bw, bh := bitmap.Size()
	w, h := d.Size()
	if x < 0 || y < 0 || bw <= 0 || bh <= 0 || int(x)+bw > int(w) || int(y)+bh > int(h) {
		return ErrOutOfBounds
	}
	if len(d.fbs) == 0 {
		return ErrInvalidFramebuffer
	}

	if d.rotation == drivers.Rotation0 {
		bpp := bytesPerPixel[T]()
		src := bitmap.RawBuffer()
		dst := d.fbs[d.backIdx]
		srcStride := bw * bpp
		dstStride := int(d.width) * bpp
		dstOff := int(y)*dstStride + int(x)*bpp
		srcOff := 0
		for range bh {
			if d.reversed {
				copyReversed(dst[dstOff:dstOff+srcStride], src[srcOff:srcOff+srcStride], bpp)
			} else {
				copyWords(dst[dstOff:dstOff+srcStride], src[srcOff:srcOff+srcStride])
			}
			dstOff += dstStride
			srcOff += srcStride
		}
		return nil
	}

	for row := range bh {
		for col := range bw {
			px, py := d.mapCoord(x+int16(col), y+int16(row))
			d.writeNative(px, py, bitmap.Get(col, row))
		}
	}
	return nil
}

// FillScreen fills the entire display with c.
func (d *DeviceOf[T]) FillScreen(c color.RGBA) {
	w, h := d.Size()
	_ = d.FillRectangle(0, 0, w, h, c)
}

// DrawFastHLine draws a horizontal line from x0 to x1 (inclusive) at y.
func (d *DeviceOf[T]) DrawFastHLine(x0, x1, y int16, c color.RGBA) {
	if x0 > x1 {
		x0, x1 = x1, x0
	}
	_ = d.FillRectangle(x0, y, x1-x0+1, 1, c)
}

// DrawFastVLine draws a vertical line from y0 to y1 (inclusive) at x.
func (d *DeviceOf[T]) DrawFastVLine(x, y0, y1 int16, c color.RGBA) {
	if y0 > y1 {
		y0, y1 = y1, y0
	}
	_ = d.FillRectangle(x, y0, 1, y1-y0+1, c)
}

// Streamer returns the underlying hal.DSIStreamer.
func (d *DeviceOf[T]) Streamer() hal.DSIStreamer {
	return d.streamer
}

func (d *DeviceOf[T]) fillRectRaw(x, y, width, height int16, c T) {
	bpp := bytesPerPixel[T]()
	dst := d.fbs[d.backIdx]
	stride := int(d.width) * bpp
	firstOff := int(y)*stride + int(x)*bpp

	// Fill the first row directly, then copy it to subsequent rows.
	for col := range int(width) {
		writeColorAt(dst, firstOff+col*bpp, c, d.reversed)
	}
	rowBytes := int(width) * bpp
	firstRow := dst[firstOff : firstOff+rowBytes]
	for row := 1; row < int(height); row++ {
		off := firstOff + row*stride
		copyWords(dst[off:off+rowBytes], firstRow)
	}
}

// copyWords copies src to dst, which must have the same length and not overlap.
// It moves 32 bits at a time where the alignment allows, because the memmove
// behind copy is built for size and moves single bytes.
func copyWords(dst, src []byte) {
	const wordSize = 4
	n := len(src)
	if n < 2*wordSize || len(dst) != n {
		copy(dst, src)
		return
	}
	dstAddr := uintptr(unsafe.Pointer(&dst[0]))
	srcAddr := uintptr(unsafe.Pointer(&src[0]))
	if (dstAddr^srcAddr)%wordSize != 0 {
		copy(dst, src)
		return
	}

	head := int(-dstAddr % wordSize)
	copy(dst[:head], src[:head])
	words := (n - head) / wordSize
	dstWords := unsafe.Slice((*uint32)(unsafe.Pointer(&dst[head])), words)
	srcWords := unsafe.Slice((*uint32)(unsafe.Pointer(&src[head])), words)
	for i, w := range srcWords {
		dstWords[i] = w
	}
	tail := head + words*wordSize
	copy(dst[tail:], src[tail:])
}

func (d *DeviceOf[T]) writeNative(px, py int16, c T) {
	bpp := bytesPerPixel[T]()
	off := (int(py)*int(d.width) + int(px)) * bpp
	writeColorAt(d.fbs[d.backIdx], off, c, d.reversed)
}

func (d *DeviceOf[T]) mapCoord(x, y int16) (px, py int16) {
	switch d.rotation {
	case drivers.Rotation90:
		return d.width - 1 - y, x
	case drivers.Rotation180:
		return d.width - 1 - x, d.height - 1 - y
	case drivers.Rotation270:
		return y, d.height - 1 - x
	case drivers.Rotation0Mirror:
		return d.width - 1 - x, y
	case drivers.Rotation90Mirror:
		return d.width - 1 - y, d.height - 1 - x
	case drivers.Rotation180Mirror:
		return x, d.height - 1 - y
	case drivers.Rotation270Mirror:
		return y, x
	default:
		return x, y
	}
}

func isTransposed(r drivers.Rotation) bool {
	switch r {
	case drivers.Rotation90, drivers.Rotation270, drivers.Rotation90Mirror, drivers.Rotation270Mirror:
		return true
	default:
		return false
	}
}

func bytesPerPixel[T Color]() int {
	var zero T
	return int(unsafe.Sizeof(zero))
}

// copyReversed copies pixels of bpp bytes and reverses the bytes of each pixel.
// dst and src must have the same length.
func copyReversed(dst, src []byte, bpp int) {
	if bpp == 2 && len(src) > 0 {
		dstAddr := uintptr(unsafe.Pointer(&dst[0]))
		srcAddr := uintptr(unsafe.Pointer(&src[0]))
		if (dstAddr|srcAddr)%2 == 0 {
			out := unsafe.Slice((*uint16)(unsafe.Pointer(&dst[0])), len(src)/2)
			for i, v := range unsafe.Slice((*uint16)(unsafe.Pointer(&src[0])), len(src)/2) {
				out[i] = v<<8 | v>>8
			}
			return
		}
	}
	for i := 0; i < len(src); i += bpp {
		for j := range bpp {
			dst[i+j] = src[i+bpp-1-j]
		}
	}
}

func writeColorAt[T Color](dst []byte, off int, c T, reversed bool) {
	switch v := any(c).(type) {
	case pixel.RGB565BE:
		// The low byte of an RGB565BE value is the high byte of the color.
		if reversed {
			v = v<<8 | v>>8
		}
		dst[off] = byte(v)
		dst[off+1] = byte(v >> 8)
	case pixel.RGB888:
		if reversed {
			v.R, v.B = v.B, v.R
		}
		dst[off] = v.R
		dst[off+1] = v.G
		dst[off+2] = v.B
	}
}
