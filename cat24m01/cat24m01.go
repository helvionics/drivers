// Package cat24m01 implements a zero-allocation driver for the ON Semiconductor
// CAT24M01 (CAT24M01WI) 1 Mbit (128 KB) I2C EEPROM over hal.I2C.
package cat24m01

import (
	"errors"
	"time"

	"go.helvionics.tech/soc/hal"
)

const (
	// DefaultAddress is the base 7-bit I2C address when A2=0, A1=0.
	// Bit 0 carries address bit A16 (0 = lower 64 KB, 1 = upper 64 KB).
	DefaultAddress uint16 = 0x50

	// Size is the total capacity of the CAT24M01 in bytes (128 KB).
	Size int64 = 128 * 1024
	// PageSize is the hardware page write buffer size in bytes.
	PageSize int64 = 256

	bankSize      = int64(64 * 1024)
	writePollMax  = 20 // up to 20 ms ACK polling (datasheet tWR max = 5 ms)
	writePollStep = 1 * time.Millisecond
)

var (
	ErrOutOfRange   = errors.New("cat24m01: offset out of range")
	ErrWriteTimeout = errors.New("cat24m01: write cycle timeout")
)

// Device represents a CAT24M01 128 KB I2C EEPROM implementing hal.BlockDevice.
type Device struct {
	Address uint16
	bus     hal.I2C
	pageBuf [2 + PageSize]byte
}

var _ hal.BlockDevice = (*Device)(nil)

// New returns a CAT24M01 Device on bus using the given 7-bit base address
// (A2/A1 bits; bit 0 is masked off and controlled automatically by A16).
func New(bus hal.I2C, address uint16) *Device {
	if address == 0 {
		address = DefaultAddress
	}
	return &Device{
		Address: address &^ 1,
		bus:     bus,
	}
}

func (d *Device) Size() int64           { return Size }
func (d *Device) WriteBlockSize() int64 { return PageSize }
func (d *Device) EraseBlockSize() int64 { return 1 }

// EraseBlocks is a no-op because EEPROM supports direct byte/page overwrite.
func (d *Device) EraseBlocks(start, length int64) error { return nil }

func (d *Device) devAddr(off int64) uint16 {
	return d.Address | uint16((off>>16)&1)
}

// ReadAt reads len(p) bytes starting at byte offset off, automatically handling
// the 64 KB A16 bank boundary.
func (d *Device) ReadAt(p []byte, off int64) (int, error) {
	if off < 0 || off+int64(len(p)) > Size {
		return 0, ErrOutOfRange
	}
	var addrBuf [2]byte
	done := 0
	for done < len(p) {
		cur := off + int64(done)
		remInBank := int(bankSize - (cur % bankSize))
		chunk := min(len(p)-done, remInBank)

		addrBuf[0] = byte(cur >> 8)
		addrBuf[1] = byte(cur)
		if err := d.bus.Tx(d.devAddr(cur), addrBuf[:], p[done:done+chunk]); err != nil {
			return done, err
		}
		done += chunk
	}
	return done, nil
}

// WriteAt writes len(p) bytes starting at byte offset off, splitting across
// 256-byte page boundaries and ACK-polling after each page write cycle.
func (d *Device) WriteAt(p []byte, off int64) (int, error) {
	if off < 0 || off+int64(len(p)) > Size {
		return 0, ErrOutOfRange
	}
	done := 0
	for done < len(p) {
		cur := off + int64(done)
		remInPage := int(PageSize - (cur % PageSize))
		chunk := min(len(p)-done, remInPage)

		d.pageBuf[0] = byte(cur >> 8)
		d.pageBuf[1] = byte(cur)
		copy(d.pageBuf[2:2+chunk], p[done:done+chunk])

		addr := d.devAddr(cur)
		if err := d.bus.Tx(addr, d.pageBuf[:2+chunk], nil); err != nil {
			return done, err
		}
		if err := d.waitWriteComplete(addr); err != nil {
			return done, err
		}
		done += chunk
	}
	return done, nil
}

func (d *Device) waitWriteComplete(addr uint16) error {
	for range writePollMax {
		time.Sleep(writePollStep)
		if err := d.bus.Tx(addr, nil, nil); err == nil {
			return nil
		}
	}
	return ErrWriteTimeout
}
