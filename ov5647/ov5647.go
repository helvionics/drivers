// Package ov5647 implements an MCU-agnostic SCCB/I2C driver for the OmniVision
// OV5647 5 MP CMOS image sensor (Raspberry Pi Camera Module v1 / Waveshare OV5647).
package ov5647

import (
	"errors"
	"time"

	"go.helvionics.tech/soc/hal"
)

const (
	// DefaultI2CAddr is the 7-bit SCCB/I2C slave address of the OV5647.
	DefaultI2CAddr uint16 = 0x36

	// ChipID is the expected 16-bit value of registers 0x300A (high) and 0x300B (low).
	ChipID uint16 = 0x5647
)

// Register addresses used for control and identification.
const (
	regSleepMode   uint16 = 0x0100
	regSWReset     uint16 = 0x0103
	regSensorIDH   uint16 = 0x300A
	regSensorIDL   uint16 = 0x300B
	regVFlip       uint16 = 0x3820
	regMirror      uint16 = 0x3821
	regAEWPT       uint16 = 0x3A0F
	regAEBPT       uint16 = 0x3A10
	regAEVPT       uint16 = 0x3A11
	regAEWPTIn     uint16 = 0x3A1B
	regAEBPTIn     uint16 = 0x3A1E
	regAELowVPT    uint16 = 0x3A1F
	regMIPICtrl00  uint16 = 0x4800
	regTestPattern uint16 = 0x503D

	mipiCtrlClockLaneGate    uint8 = 1 << 5
	mipiCtrlBusIdle          uint8 = 1 << 2
	mipiCtrlClockLaneDisable uint8 = 1 << 0

	defaultAETarget uint8 = 0x68
)

var (
	ErrNoBus      = errors.New("ov5647: I2C bus is nil")
	ErrBadChipID  = errors.New("ov5647: unexpected chip ID")
	ErrBadMode    = errors.New("ov5647: unsupported sensor mode")
	ErrNotStarted = errors.New("ov5647: sensor not configured")
)

// Mode selects a pre-tuned OV5647 MIPI CSI-2 streaming configuration.
type Mode uint8

const (
	// Mode800x640RAW8 streams 800x640 RAW8 Bayer (GBRG) at 50 fps over 2 MIPI
	// lanes at 400 Mbps per lane.
	Mode800x640RAW8 Mode = iota
)

// ModeSpec describes the CSI and ISP parameters required by a sensor mode.
type ModeSpec struct {
	Width           uint16
	Height          uint16
	NumDataLanes    uint8
	LaneBitRateMbps uint32
	InputFormat     hal.CameraFormat
	BayerOrder      hal.BayerOrder
	FPS             uint8
}

// ModeInfo returns the CSI/ISP parameters for m.
func ModeInfo(m Mode) ModeSpec {
	switch m {
	case Mode800x640RAW8:
		return ModeSpec{
			Width:           800,
			Height:          640,
			NumDataLanes:    2,
			LaneBitRateMbps: 400,
			InputFormat:     hal.CameraFormatRAW8,
			BayerOrder:      hal.BayerGBRG,
			FPS:             50,
		}
	default:
		return ModeSpec{}
	}
}

// Config configures the OV5647 sensor.
type Config struct {
	Mode Mode
}

// Device controls an OV5647 camera sensor over hal.I2C.
type Device struct {
	i2c     hal.I2C
	addr    uint16
	mode    Mode
	inited  bool
	sleepFn func(time.Duration)
}

// New returns an OV5647 device bound to bus and 7-bit I2C address addr.
// Passing addr == 0 uses DefaultI2CAddr (0x36).
func New(bus hal.I2C, addr uint16) Device {
	if addr == 0 {
		addr = DefaultI2CAddr
	}
	return Device{
		i2c:     bus,
		addr:    addr,
		sleepFn: time.Sleep,
	}
}

func (d *Device) sleep(dur time.Duration) {
	if d.sleepFn != nil {
		d.sleepFn(dur)
		return
	}
	time.Sleep(dur)
}

// ReadChipID reads the 16-bit sensor model ID (0x300A:0x300B).
func (d *Device) ReadChipID() (uint16, error) {
	if d.i2c == nil {
		return 0, ErrNoBus
	}
	hi, err := d.readReg(regSensorIDH)
	if err != nil {
		return 0, err
	}
	lo, err := d.readReg(regSensorIDL)
	if err != nil {
		return 0, err
	}
	return uint16(hi)<<8 | uint16(lo), nil
}

// Configure probes the chip ID, resets the sensor, loads the selected mode
// register table, configures default auto-exposure thresholds, and leaves the
// MIPI output stopped until Start is called.
func (d *Device) Configure(cfg Config) error {
	if d.i2c == nil {
		return ErrNoBus
	}
	var table []regVal
	switch cfg.Mode {
	case Mode800x640RAW8:
		table = mode800x640RAW8Regs[:]
	default:
		return ErrBadMode
	}

	id, err := d.ReadChipID()
	if err != nil {
		return err
	}
	if id != ChipID {
		return ErrBadChipID
	}

	// Software reset and force clock lane into LP-11 state.
	if err := d.writeReg(regSleepMode, 0x00); err != nil {
		return err
	}
	if err := d.writeReg(regSWReset, 0x01); err != nil {
		return err
	}
	d.sleep(10 * time.Millisecond)
	if err := d.writeReg(regMIPICtrl00, mipiCtrlClockLaneDisable); err != nil {
		return err
	}

	// Program mode register table.
	for _, rv := range table {
		if err := d.writeReg(rv.reg, rv.val); err != nil {
			return err
		}
	}

	if err := d.setAETarget(defaultAETarget); err != nil {
		return err
	}

	d.mode = cfg.Mode
	d.inited = true
	return d.Stop()
}

// Start enables MIPI CSI-2 streaming on the sensor.
func (d *Device) Start() error {
	if !d.inited {
		return ErrNotStarted
	}
	val := mipiCtrlBusIdle | mipiCtrlClockLaneGate
	if err := d.writeReg(regMIPICtrl00, val); err != nil {
		return err
	}
	return d.writeReg(regSleepMode, 0x01)
}

// Stop halts MIPI CSI-2 streaming and gates the clock lane into LP-11.
func (d *Device) Stop() error {
	if !d.inited {
		return ErrNotStarted
	}
	val := mipiCtrlBusIdle | mipiCtrlClockLaneGate | mipiCtrlClockLaneDisable
	if err := d.writeReg(regMIPICtrl00, val); err != nil {
		return err
	}
	return d.writeReg(regSleepMode, 0x00)
}

// SetTestPattern enables or disables the OV5647 internal color-bar test pattern.
func (d *Device) SetTestPattern(enable bool) error {
	if !d.inited {
		return ErrNotStarted
	}
	var bit uint8
	if enable {
		bit = 1
	}
	return d.setRegBit(regTestPattern, 7, bit)
}

// SetMirror enables or disables horizontal mirroring.
func (d *Device) SetMirror(enable bool) error {
	if !d.inited {
		return ErrNotStarted
	}
	var bit uint8
	if enable {
		bit = 1
	}
	return d.setRegBit(regMirror, 1, bit)
}

// SetVFlip enables or disables vertical flipping.
func (d *Device) SetVFlip(enable bool) error {
	if !d.inited {
		return ErrNotStarted
	}
	var bit uint8
	if enable {
		bit = 1
	}
	return d.setRegBit(regVFlip, 1, bit)
}

func (d *Device) setAETarget(target uint8) error {
	aeLow := uint8(int(target) * 23 / 25)
	aeHigh := uint8(int(target) * 27 / 25)
	fastHigh := min(int(aeHigh)<<1, 255)
	fastLow := int(aeLow) >> 1

	regs := [6]regVal{
		{regAEWPT, aeHigh},
		{regAEBPT, aeLow},
		{regAEVPT, uint8(fastHigh)},
		{regAELowVPT, uint8(fastLow)},
		{regAEWPTIn, aeHigh},
		{regAEBPTIn, aeLow},
	}
	for _, rv := range regs {
		if err := d.writeReg(rv.reg, rv.val); err != nil {
			return err
		}
	}
	return nil
}

func (d *Device) writeReg(reg uint16, val uint8) error {
	buf := [3]byte{byte(reg >> 8), byte(reg), val}
	return d.i2c.Tx(d.addr, buf[:], nil)
}

func (d *Device) readReg(reg uint16) (uint8, error) {
	w := [2]byte{byte(reg >> 8), byte(reg)}
	var r [1]byte
	if err := d.i2c.Tx(d.addr, w[:], r[:]); err != nil {
		return 0, err
	}
	return r[0], nil
}

func (d *Device) setRegBit(reg uint16, shift uint8, bit uint8) error {
	v, err := d.readReg(reg)
	if err != nil {
		return err
	}
	mask := uint8(1 << shift)
	v = (v &^ mask) | ((bit & 1) << shift)
	return d.writeReg(reg, v)
}
