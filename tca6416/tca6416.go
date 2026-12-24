// Package tca6416 implements a zero-allocation driver for the Texas Instruments
// TCA6416A (TCA6416ARTWR) 16-bit I2C/SMBus I/O expander over hal.I2C.
package tca6416

import (
	"errors"

	"go.helvionics.tech/soc/hal"
)

const (
	// DefaultAddress is the 7-bit I2C address when ADDR is tied low (GND).
	DefaultAddress uint16 = 0x20
	// AltAddress is the 7-bit I2C address when ADDR is tied high (VCC).
	AltAddress uint16 = 0x21

	regInput0  = uint8(0x00)
	regOutput0 = uint8(0x02)
	regPolInv0 = uint8(0x04)
	regConfig0 = uint8(0x06)

	maxPins = uint8(16)
)

var ErrInvalidPin = errors.New("tca6416: pin index out of range (0..15)")

// PinMode configures a TCA6416A expander pin direction.
type PinMode uint8

const (
	PinInput PinMode = iota
	PinOutput
)

// PinConfig holds direction configuration for a TCA6416A expander pin.
type PinConfig struct {
	Mode PinMode
}

// Device represents a TCA6416A 16-bit I2C I/O expander.
type Device struct {
	Address uint16
	bus     hal.I2C
}

// Pin is a GPIO-like handle to a single pin (0..15) on a TCA6416A expander.
// It implements hal.InputPin and exposes Configure/High/Low/Set/Toggle/Get
// matching standard TinyGo GPIO pins.
type Pin struct {
	dev *Device
	pin uint8
}

var _ hal.InputPin = Pin{}

// Pin returns a GPIO-like handle for expander pin n (0..15).
func (d *Device) Pin(n uint8) Pin {
	return Pin{dev: d, pin: n}
}

// Configure sets the pin direction (PinInput or PinOutput).
func (p Pin) Configure(cfg PinConfig) {
	if p.dev == nil {
		return
	}
	_ = p.dev.ConfigurePin(p.pin, cfg.Mode == PinOutput)
}

// Set drives the output pin high or low.
func (p Pin) Set(high bool) {
	if p.dev == nil {
		return
	}
	_ = p.dev.Set(p.pin, high)
}

// High drives the output pin high.
func (p Pin) High() { p.Set(true) }

// Low drives the output pin low.
func (p Pin) Low() { p.Set(false) }

// Toggle inverts the current output latch state of the pin.
func (p Pin) Toggle() {
	if p.dev == nil || p.pin >= maxPins {
		return
	}
	r := regOutput0 + (p.pin / 8)
	val, err := p.dev.readReg(r)
	if err != nil {
		return
	}
	_ = p.dev.writeReg(r, val^(1<<(p.pin%8)))
}

// Get reads the live logic level of the pin (implements hal.InputPin).
func (p Pin) Get() bool {
	if p.dev == nil {
		return false
	}
	v, err := p.dev.Get(p.pin)
	if err != nil {
		return false
	}
	return v
}

// New returns a TCA6416A Device on bus at the given 7-bit address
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

func (d *Device) readRegPair(baseReg uint8) (uint16, error) {
	var regBuf [1]byte
	var val [2]byte
	regBuf[0] = baseReg
	if err := d.bus.Tx(d.Address, regBuf[:], val[:]); err != nil {
		return 0, err
	}
	return uint16(val[0]) | (uint16(val[1]) << 8), nil
}

func (d *Device) readReg(r uint8) (uint8, error) {
	var regBuf [1]byte
	var val [1]byte
	regBuf[0] = r
	if err := d.bus.Tx(d.Address, regBuf[:], val[:]); err != nil {
		return 0, err
	}
	return val[0], nil
}

func (d *Device) writeReg(r, v uint8) error {
	var buf [2]byte
	buf[0] = r
	buf[1] = v
	return d.bus.Tx(d.Address, buf[:], nil)
}

// ReadInputs returns the live 16-bit input state across Port 0 (bits 0..7) and Port 1 (bits 8..15).
func (d *Device) ReadInputs() (uint16, error) { return d.readRegPair(regInput0) }

// ReadOutputs returns the 16-bit output latch register state across Ports 0 and 1.
func (d *Device) ReadOutputs() (uint16, error) { return d.readRegPair(regOutput0) }

// ReadConfig returns the 16-bit direction register (1 = input, 0 = output).
func (d *Device) ReadConfig() (uint16, error) { return d.readRegPair(regConfig0) }

// ConfigurePin sets pin (0..15) as output (isOutput=true) or input (isOutput=false).
func (d *Device) ConfigurePin(pin uint8, isOutput bool) error {
	if pin >= maxPins {
		return ErrInvalidPin
	}
	r := regConfig0 + (pin / 8)
	bit := uint8(1 << (pin % 8))
	val, err := d.readReg(r)
	if err != nil {
		return err
	}
	if isOutput {
		val &^= bit
	} else {
		val |= bit
	}
	return d.writeReg(r, val)
}

// Set drives output pin (0..15) high or low.
func (d *Device) Set(pin uint8, high bool) error {
	if pin >= maxPins {
		return ErrInvalidPin
	}
	r := regOutput0 + (pin / 8)
	bit := uint8(1 << (pin % 8))
	val, err := d.readReg(r)
	if err != nil {
		return err
	}
	if high {
		val |= bit
	} else {
		val &^= bit
	}
	return d.writeReg(r, val)
}

// Get reads the live logic level of pin (0..15).
func (d *Device) Get(pin uint8) (bool, error) {
	if pin >= maxPins {
		return false, ErrInvalidPin
	}
	r := regInput0 + (pin / 8)
	val, err := d.readReg(r)
	if err != nil {
		return false, err
	}
	return val&(1<<(pin%8)) != 0, nil
}
