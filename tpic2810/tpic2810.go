// Package tpic2810 implements a zero-allocation driver for the Texas Instruments
// TPIC2810 (TPIC2810D) 8-bit I2C open-drain LED driver over hal.I2C.
package tpic2810

import (
	"errors"

	"go.helvionics.tech/soc/hal"
)

const (
	// DefaultAddress is the base 7-bit I2C address (0x60..0x67 via A2..A0).
	DefaultAddress uint16 = 0x60

	cmdRead           = uint8(0x11)
	cmdWriteShiftReg  = uint8(0x11)
	cmdLoadOutput     = uint8(0x22)
	cmdWriteImmediate = uint8(0x44)

	maxOutputs = uint8(8)
)

var ErrInvalidPin = errors.New("tpic2810: output index out of range (0..7)")

// Device represents a TPIC2810 8-bit I2C LED driver.
type Device struct {
	Address uint16
	bus     hal.I2C
	mask    uint8
}

// Pin is a GPIO-like output handle to a single channel (0..7) on a TPIC2810.
type Pin struct {
	dev *Device
	pin uint8
}

// New returns a TPIC2810 Device on bus at the given 7-bit address
// (DefaultAddress if address == 0).
func New(bus hal.I2C, address uint16) *Device {
	if address == 0 {
		address = DefaultAddress
	}
	return &Device{
		Address: address,
		bus:     bus,
	}
}

// Connected probes the device address on the I2C bus.
func (d *Device) Connected() bool {
	return d.bus.Tx(d.Address, nil, nil) == nil
}

// Mask returns the last written 8-bit output mask.
func (d *Device) Mask() uint8 { return d.mask }

// SetMask writes mask to the shift register and immediately updates all 8 outputs.
func (d *Device) SetMask(mask uint8) error {
	var buf [2]byte
	buf[0] = cmdWriteImmediate
	buf[1] = mask
	if err := d.bus.Tx(d.Address, buf[:], nil); err != nil {
		return err
	}
	d.mask = mask
	return nil
}

// Set turns output channel n (0..7) on or off.
func (d *Device) Set(n uint8, on bool) error {
	if n >= maxOutputs {
		return ErrInvalidPin
	}
	next := d.mask
	if on {
		next |= 1 << n
	} else {
		next &^= 1 << n
	}
	return d.SetMask(next)
}

// On turns output channel n (0..7) on.
func (d *Device) On(n uint8) error { return d.Set(n, true) }

// Off turns output channel n (0..7) off.
func (d *Device) Off(n uint8) error { return d.Set(n, false) }

// Toggle inverts output channel n (0..7).
func (d *Device) Toggle(n uint8) error {
	if n >= maxOutputs {
		return ErrInvalidPin
	}
	return d.SetMask(d.mask ^ (1 << n))
}

// Pin returns a GPIO-like handle for output channel n (0..7).
func (d *Device) Pin(n uint8) Pin {
	return Pin{dev: d, pin: n}
}

// Set drives the output channel on (high=true) or off (high=false).
func (p Pin) Set(high bool) {
	if p.dev == nil {
		return
	}
	_ = p.dev.Set(p.pin, high)
}

// High turns the LED channel on.
func (p Pin) High() { p.Set(true) }

// Low turns the LED channel off.
func (p Pin) Low() { p.Set(false) }

// Toggle inverts the LED channel state.
func (p Pin) Toggle() {
	if p.dev == nil {
		return
	}
	_ = p.dev.Toggle(p.pin)
}

// Get reports the cached output state of the LED channel.
func (p Pin) Get() bool {
	if p.dev == nil || p.pin >= maxOutputs {
		return false
	}
	return p.dev.mask&(1<<p.pin) != 0
}
