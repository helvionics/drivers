package ov5647

import (
	"errors"
	"testing"
	"time"

	"go.helvionics.tech/soc/hal"
)

type mockI2C struct {
	regs   map[uint16]uint8
	writes []regVal
	addr   uint16
	err    error
}

func newMockI2C() *mockI2C {
	return &mockI2C{
		regs: map[uint16]uint8{
			regSensorIDH: 0x56,
			regSensorIDL: 0x47,
		},
	}
}

func (m *mockI2C) Tx(addr uint16, w, r []byte) error {
	if m.err != nil {
		return m.err
	}
	m.addr = addr
	if len(w) == 2 && len(r) == 1 {
		reg := uint16(w[0])<<8 | uint16(w[1])
		r[0] = m.regs[reg]
		return nil
	}
	if len(w) == 3 && len(r) == 0 {
		reg := uint16(w[0])<<8 | uint16(w[1])
		val := w[2]
		m.regs[reg] = val
		m.writes = append(m.writes, regVal{reg: reg, val: val})
		return nil
	}
	return errors.New("unexpected I2C transfer length")
}

func TestConfigureStartStop(t *testing.T) {
	bus := newMockI2C()
	dev := New(bus, 0)
	dev.sleepFn = func(time.Duration) {}

	if err := dev.Configure(Config{Mode: Mode800x640RAW8}); err != nil {
		t.Fatalf("Configure failed: %v", err)
	}
	if bus.addr != DefaultI2CAddr {
		t.Errorf("I2C addr = 0x%02x, want 0x%02x", bus.addr, DefaultI2CAddr)
	}
	// Configure leaves streaming disabled.
	if got := bus.regs[regSleepMode]; got != 0x00 {
		t.Errorf("regSleepMode after Configure = 0x%02x, want 0x00", got)
	}
	if got := bus.regs[regMIPICtrl00]; got != (mipiCtrlBusIdle | mipiCtrlClockLaneGate | mipiCtrlClockLaneDisable) {
		t.Errorf("regMIPICtrl00 after Configure = 0x%02x", got)
	}

	if err := dev.Start(); err != nil {
		t.Fatalf("Start failed: %v", err)
	}
	if got := bus.regs[regSleepMode]; got != 0x01 {
		t.Errorf("regSleepMode after Start = 0x%02x, want 0x01", got)
	}
	if got := bus.regs[regMIPICtrl00]; got != (mipiCtrlBusIdle | mipiCtrlClockLaneGate) {
		t.Errorf("regMIPICtrl00 after Start = 0x%02x", got)
	}

	if err := dev.Stop(); err != nil {
		t.Fatalf("Stop failed: %v", err)
	}
	if got := bus.regs[regSleepMode]; got != 0x00 {
		t.Errorf("regSleepMode after Stop = 0x%02x, want 0x00", got)
	}
}

func TestControls(t *testing.T) {
	bus := newMockI2C()
	dev := New(bus, DefaultI2CAddr)
	dev.sleepFn = func(time.Duration) {}

	if err := dev.Configure(Config{Mode: Mode800x640RAW8}); err != nil {
		t.Fatalf("Configure failed: %v", err)
	}

	if err := dev.SetTestPattern(true); err != nil {
		t.Fatalf("SetTestPattern(true) failed: %v", err)
	}
	if bus.regs[regTestPattern]&0x80 == 0 {
		t.Errorf("test pattern bit not set: 0x%02x", bus.regs[regTestPattern])
	}

	if err := dev.SetMirror(false); err != nil {
		t.Fatalf("SetMirror(false) failed: %v", err)
	}
	if bus.regs[regMirror]&0x02 != 0 {
		t.Errorf("mirror bit not cleared: 0x%02x", bus.regs[regMirror])
	}

	if err := dev.SetVFlip(true); err != nil {
		t.Fatalf("SetVFlip(true) failed: %v", err)
	}
	if bus.regs[regVFlip]&0x02 == 0 {
		t.Errorf("vflip bit not set: 0x%02x", bus.regs[regVFlip])
	}
}

func TestErrorsAndModeInfo(t *testing.T) {
	bus := newMockI2C()
	bus.regs[regSensorIDH] = 0x12
	dev := New(bus, 0)
	dev.sleepFn = func(time.Duration) {}

	if err := dev.Configure(Config{Mode: Mode800x640RAW8}); !errors.Is(err, ErrBadChipID) {
		t.Errorf("Configure with wrong chip ID = %v, want ErrBadChipID", err)
	}
	if err := dev.Start(); !errors.Is(err, ErrNotStarted) {
		t.Errorf("Start before Configure = %v, want ErrNotStarted", err)
	}

	spec := ModeInfo(Mode800x640RAW8)
	if spec.Width != 800 || spec.Height != 640 || spec.NumDataLanes != 2 ||
		spec.LaneBitRateMbps != 400 || spec.InputFormat != hal.CameraFormatRAW8 ||
		spec.BayerOrder != hal.BayerGBRG {
		t.Errorf("unexpected ModeInfo: %+v", spec)
	}
}
