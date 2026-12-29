// Package rpidisplay implements a TinyGo Pixel-compatible display driver for
// the Official Raspberry Pi 7" Touch Display v1 (800x480, 1-lane MIPI DSI,
// Toshiba TC358762 DSI-to-DPI bridge, and ATtiny I2C control MCU at 0x45).
package rpidisplay

import (
	"errors"
	"time"

	"go.helvionics.tech/drivers/fbdisplay"
	"go.helvionics.tech/soc/hal"
	"tinygo.org/x/drivers"
	"tinygo.org/x/drivers/pixel"
)

// Facts of the Official Raspberry Pi 7" Display v1. The I2C bus must run at
// 100 kHz.
const (
	DefaultI2CAddr  uint16 = 0x45
	Width                  = 800
	Height                 = 480
	Lanes                  = 1
	LaneBitRateMbps        = 720 // For RGB565 at DefaultTimings.
)

// Errors returned by the Raspberry Pi 7" display driver.
var (
	ErrNoI2C          = errors.New("rpidisplay: I2C bus is nil")
	ErrNoDSI          = errors.New("rpidisplay: DSI controller is nil")
	ErrUnexpectedID   = errors.New("rpidisplay: unexpected ATtiny MCU ID")
	ErrPowerOnTimeout = errors.New("rpidisplay: panel power-on timeout")
)

// ATtiny I2C control MCU register addresses (7-bit slave address 0x45).
const (
	regID      uint8 = 0x80
	regPortA   uint8 = 0x81
	regPortB   uint8 = 0x82
	regPowerOn uint8 = 0x85
	regPWM     uint8 = 0x86

	attinyIDRev1 uint8 = 0xC3
	attinyIDRev2 uint8 = 0xDE
)

// Toshiba TC358762 DSI-to-DPI bridge register addresses (written via MIPI DSI
// Generic Long Write 0x29: 2-byte LE address + 4-byte LE value).
const (
	dsiGenericLongWrite uint8 = 0x29

	tcPPIStartPPI      uint16 = 0x0104
	tcPPILPTXTimeCnt   uint16 = 0x0114
	tcPPID0SATMR       uint16 = 0x0144
	tcPPID1SATMR       uint16 = 0x0148
	tcPPID0SClrSIPOCnt uint16 = 0x0164
	tcPPID1SClrSIPOCnt uint16 = 0x0168
	tcDSIStartDSI      uint16 = 0x0204
	tcDSILaneEnable    uint16 = 0x0210
	tcLCDCtrl          uint16 = 0x0420
	tcSPICMR           uint16 = 0x0450
	tcSysCtrl          uint16 = 0x0464
)

// Color constrains pixel formats supported by rpidisplay.
type Color = fbdisplay.Color

// Device is the default RGB565 (16-bit) Raspberry Pi 7" display device.
type Device = DeviceOf[pixel.RGB565BE]

// Config configures the Raspberry Pi 7" panel and its framebuffer renderer.
type Config struct {
	fbdisplay.Config

	// Brightness sets the initial PWM backlight level (0..255).
	// When 0 and StartDark is false, defaults to 255 (full brightness).
	Brightness uint8

	// StartDark keeps the backlight at 0 after Configure when true.
	StartDark bool
}

// DeviceOf is a generic Raspberry Pi 7" display device for pixel format T.
type DeviceOf[T Color] struct {
	fbdisplay.DeviceOf[T]
	ctrl    hal.DSIController
	i2c     hal.I2C
	addr    uint16
	sleepFn func(time.Duration)
}

var _ drivers.Displayer = (*Device)(nil)

// DefaultTimings returns the native 800x480 video timings for the Raspberry Pi
// and Waveshare 800x480 MIPI DSI displays (30.0 MHz PCLK = 240 MHz / 8, ~60.4 Hz).
func DefaultTimings() hal.VideoTimings {
	return hal.VideoTimings{
		PCLK:        30_000_000,
		HActive:     Width,
		HFrontPorch: 40,
		HSyncWidth:  48,
		HBackPorch:  40,
		VActive:     Height,
		VFrontPorch: 23,
		VSyncWidth:  3,
		VBackPorch:  29,
	}
}

// New creates a new RGB565 Raspberry Pi 7" display device.
// Pass DefaultI2CAddr (0x45) for addr, or 0 to use DefaultI2CAddr.
func New(ctrl hal.DSIController, streamer hal.DSIStreamer, bus hal.I2C, addr uint16) Device {
	return NewOf[pixel.RGB565BE](ctrl, streamer, bus, addr)
}

// NewOf creates a new Raspberry Pi 7" display device for pixel format T.
func NewOf[T Color](ctrl hal.DSIController, streamer hal.DSIStreamer, bus hal.I2C, addr uint16) DeviceOf[T] {
	if addr == 0 {
		addr = DefaultI2CAddr
	}
	return DeviceOf[T]{
		DeviceOf: fbdisplay.NewOf[T](streamer),
		ctrl:     ctrl,
		i2c:      bus,
		addr:     addr,
		sleepFn:  time.Sleep,
	}
}

// Configure powers on the display via the ATtiny I2C MCU, initializes the
// TC358762 DSI-to-DPI bridge over DSI command mode, starts continuous video
// scanout via fbdisplay, and enables the PWM backlight.
func (d *DeviceOf[T]) Configure(cfg Config) error {
	if d.i2c == nil {
		return ErrNoI2C
	}
	if d.ctrl == nil {
		return ErrNoDSI
	}
	if d.sleepFn == nil {
		d.sleepFn = time.Sleep
	}

	if err := d.powerOnMCU(); err != nil {
		return err
	}
	if err := d.initTC358762(); err != nil {
		return err
	}

	fbCfg := cfg.Config
	if fbCfg.Width == 0 {
		fbCfg.Width = Width
	}
	if fbCfg.Height == 0 {
		fbCfg.Height = Height
	}
	if err := d.DeviceOf.Configure(fbCfg); err != nil {
		return err
	}

	level := cfg.Brightness
	if level == 0 && !cfg.StartDark {
		level = 255
	}
	return d.SetBrightness(level)
}

// SetBrightness sets the PWM backlight intensity (0 = off, 255 = full).
func (d *DeviceOf[T]) SetBrightness(level uint8) error {
	if d.i2c == nil {
		return ErrNoI2C
	}
	return d.i2cWriteReg(regPWM, level)
}

// PowerOff turns off the backlight, halts video streaming, and powers down the
// display bridge via the ATtiny MCU.
func (d *DeviceOf[T]) PowerOff() error {
	err := d.SetBrightness(0)
	if s := d.Streamer(); s != nil {
		err = errors.Join(err, s.StopVideo())
	}
	if d.i2c != nil {
		err = errors.Join(err, d.i2cWriteReg(regPowerOn, 0))
	}
	return err
}

// waitMCU waits up to 2 s for the MCU to identify itself. After a cold start it
// boots more slowly than the host.
func (d *DeviceOf[T]) waitMCU() error {
	var err error
	for range 40 {
		var id uint8
		id, err = d.i2cReadReg(regID)
		if err == nil {
			if id == attinyIDRev1 || id == attinyIDRev2 {
				return nil
			}
			err = ErrUnexpectedID
		}
		d.sleepFn(50 * time.Millisecond)
	}
	return err
}

func (d *DeviceOf[T]) powerOnMCU() error {
	if err := d.waitMCU(); err != nil {
		return err
	}

	// Power-cycle the display rails and bridge cleanly.
	if err := d.i2cWriteReg(regPowerOn, 0x00); err != nil {
		return err
	}
	d.sleepFn(10 * time.Millisecond)

	if err := d.i2cWriteReg(regPowerOn, 0x01); err != nil {
		return err
	}

	// Poll REG_PORTB bit 0 until the ATtiny reports power-good.
	ready := false
	for i := 0; i < 20; i++ {
		d.sleepFn(5 * time.Millisecond)
		v, err := d.i2cReadReg(regPortB)
		if err != nil {
			return err
		}
		if v&0x01 != 0 {
			ready = true
			break
		}
	}
	if !ready {
		return ErrPowerOnTimeout
	}

	// Default orientation (no flip) and backlight dark until video starts.
	if err := d.i2cWriteReg(regPortA, 0x00); err != nil {
		return err
	}
	return d.i2cWriteReg(regPWM, 0x00)
}

type tcRegWrite struct {
	reg uint16
	val uint32
}

// Verified TC358762 initialization sequence for Official RPi 7" Display v1
// (1-lane MIPI DSI, matching Linux panel-raspberrypi-touchscreen.c).
var tc358762InitSeq = [...]tcRegWrite{
	{tcDSILaneEnable, 0x00000003},    // Clock lane + Data lane 0
	{tcPPID0SClrSIPOCnt, 0x00000005}, // Lane 0 SIPO clear count
	{tcPPID1SClrSIPOCnt, 0x00000005}, // Lane 1 SIPO clear count
	{tcPPID0SATMR, 0x00000000},       // Lane 0 assertion timer
	{tcPPID1SATMR, 0x00000000},       // Lane 1 assertion timer
	{tcPPILPTXTimeCnt, 0x00000003},   // LPTX timing counter
	{tcSPICMR, 0x00000000},           // Disable SPI master
	{tcLCDCtrl, 0x00100150},          // RGB888 DPI output, VTGEN, HSP, LCDC enable
	{tcSysCtrl, 0x0000040F},          // System control / soft-reset release
	{tcPPIStartPPI, 0x00000001},      // Start PPI layer
	{tcDSIStartDSI, 0x00000001},      // Start DSI receiver layer
}

func (d *DeviceOf[T]) initTC358762() error {
	var buf [6]byte
	for _, rw := range tc358762InitSeq {
		buf[0] = byte(rw.reg)
		buf[1] = byte(rw.reg >> 8)
		buf[2] = byte(rw.val)
		buf[3] = byte(rw.val >> 8)
		buf[4] = byte(rw.val >> 16)
		buf[5] = byte(rw.val >> 24)
		if err := d.ctrl.WriteLong(dsiGenericLongWrite, buf[:]); err != nil {
			return err
		}
		if rw.reg == tcSysCtrl {
			d.sleepFn(100 * time.Millisecond) // Let the bridge settle before it starts.
		}
	}
	d.sleepFn(100 * time.Millisecond)
	return nil
}

func (d *DeviceOf[T]) i2cWriteReg(reg, val uint8) error {
	buf := [2]byte{reg, val}
	return d.i2c.Tx(d.addr, buf[:], nil)
}

func (d *DeviceOf[T]) i2cReadReg(reg uint8) (uint8, error) {
	w := [1]byte{reg}
	var r [1]byte
	if err := d.i2c.Tx(d.addr, w[:], r[:]); err != nil {
		return 0, err
	}
	return r[0], nil
}
