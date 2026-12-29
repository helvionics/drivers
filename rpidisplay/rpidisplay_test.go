package rpidisplay

import (
	"encoding/binary"
	"errors"
	"testing"
	"time"

	"go.helvionics.tech/drivers/fbdisplay"
	"tinygo.org/x/drivers/pixel"
)

type mockI2C struct {
	id         uint8
	idErrors   int // number of ID reads that fail before the MCU answers
	portBReady int // number of reads before bit 0 becomes 1
	portBReads int
	writes     [][2]byte
}

func (m *mockI2C) Tx(addr uint16, w, r []byte) error {
	if addr != DefaultI2CAddr {
		return ErrUnexpectedID
	}
	if len(r) == 1 && len(w) == 1 {
		switch w[0] {
		case regID:
			if m.idErrors > 0 {
				m.idErrors--
				return errNack
			}
			r[0] = m.id
		case regPortB:
			m.portBReads++
			if m.portBReads >= m.portBReady {
				r[0] = 0x01
			}
		}
		return nil
	}
	if len(w) == 2 {
		m.writes = append(m.writes, [2]byte{w[0], w[1]})
	}
	return nil
}

var errNack = errors.New("nack")

type dsiLongCall struct {
	dt  uint8
	reg uint16
	val uint32
}

type mockDSI struct {
	longs   []dsiLongCall
	fb      []byte
	started bool
	stopped bool
	swaps   int
}

func (m *mockDSI) WriteShort(dt, data0, data1 uint8) error { return nil }

func (m *mockDSI) WriteLong(dt uint8, payload []byte) error {
	if len(payload) == 6 {
		m.longs = append(m.longs, dsiLongCall{
			dt:  dt,
			reg: binary.LittleEndian.Uint16(payload[0:2]),
			val: binary.LittleEndian.Uint32(payload[2:6]),
		})
	}
	return nil
}

func (m *mockDSI) ReadShort(dt, data0, data1 uint8) ([2]byte, error) { return [2]byte{}, nil }

func (m *mockDSI) SetFramebuffer(primary []byte) error {
	m.fb = primary
	return nil
}

func (m *mockDSI) StartVideo() error {
	m.started = true
	return nil
}

func (m *mockDSI) StopVideo() error {
	m.stopped = true
	return nil
}

func (m *mockDSI) SwapFramebuffer(next []byte) error {
	m.fb = next
	m.swaps++
	return nil
}

func TestConfigureRGB565AndPowerOff(t *testing.T) {
	i2c := &mockI2C{id: attinyIDRev1, idErrors: 5, portBReady: 2}
	dsi := &mockDSI{}
	disp := New(dsi, dsi, i2c, DefaultI2CAddr)
	settled := false
	disp.sleepFn = func(d time.Duration) {
		if n := len(dsi.longs); n > 0 && dsi.longs[n-1].reg == tcSysCtrl && d >= 100*time.Millisecond {
			settled = true
		}
	}

	fb := make([]byte, 8*4*2)
	err := disp.Configure(Config{
		Config: fbdisplay.Config{
			Width:        8,
			Height:       4,
			Framebuffers: [][]byte{fb},
		},
		Brightness: 200,
	})
	if err != nil {
		t.Fatalf("Configure: %v", err)
	}
	if !dsi.started {
		t.Fatal("expected StartVideo to be called")
	}
	if len(dsi.longs) != len(tc358762InitSeq) {
		t.Fatalf("got %d TC358762 writes, want %d", len(dsi.longs), len(tc358762InitSeq))
	}
	for i, want := range tc358762InitSeq {
		got := dsi.longs[i]
		if got.dt != dsiGenericLongWrite || got.reg != want.reg || got.val != want.val {
			t.Errorf("TC358762[%d] = (dt=%#02x reg=%#04x val=%#08x), want (0x29 %#04x %#08x)",
				i, got.dt, got.reg, got.val, want.reg, want.val)
		}
	}

	if !settled {
		t.Error("no 100 ms delay between SYSCTRL and STARTPPI")
	}

	// Verify final I2C write set brightness to 200.
	last := i2c.writes[len(i2c.writes)-1]
	if last != [2]byte{regPWM, 200} {
		t.Fatalf("last I2C write = %v, want [%#02x 200]", last, regPWM)
	}

	if err := disp.PowerOff(); err != nil {
		t.Fatalf("PowerOff: %v", err)
	}
	if !dsi.stopped {
		t.Fatal("expected StopVideo on PowerOff")
	}
	if i2c.writes[len(i2c.writes)-1] != [2]byte{regPowerOn, 0} {
		t.Fatalf("expected PowerOff to clear REG_POWERON")
	}
}

func TestConfigureRGB888AndStartDark(t *testing.T) {
	i2c := &mockI2C{id: attinyIDRev2, portBReady: 1}
	dsi := &mockDSI{}
	disp := NewOf[pixel.RGB888](dsi, dsi, i2c, 0)
	disp.sleepFn = func(time.Duration) {}

	fb := make([]byte, 8*4*3)
	if err := disp.Configure(Config{
		Config: fbdisplay.Config{
			Width:        8,
			Height:       4,
			Framebuffers: [][]byte{fb},
		},
		StartDark: true,
	}); err != nil {
		t.Fatalf("Configure RGB888: %v", err)
	}
	last := i2c.writes[len(i2c.writes)-1]
	if last != [2]byte{regPWM, 0} {
		t.Fatalf("StartDark last I2C write = %v, want [%#02x 0]", last, regPWM)
	}
}

func TestConfigureErrors(t *testing.T) {
	i2cBadID := &mockI2C{id: 0x00, portBReady: 1}
	dsi := &mockDSI{}
	disp := New(dsi, dsi, i2cBadID, DefaultI2CAddr)
	disp.sleepFn = func(time.Duration) {}
	if err := disp.Configure(Config{}); err != ErrUnexpectedID {
		t.Fatalf("expected ErrUnexpectedID, got %v", err)
	}

	i2cAbsent := &mockI2C{idErrors: 1000}
	disp3 := New(dsi, dsi, i2cAbsent, DefaultI2CAddr)
	disp3.sleepFn = func(time.Duration) {}
	if err := disp3.Configure(Config{}); err != errNack {
		t.Fatalf("absent MCU: got %v, want the I2C error", err)
	}

	i2cTimeout := &mockI2C{id: attinyIDRev1, portBReady: 100}
	disp2 := New(dsi, dsi, i2cTimeout, DefaultI2CAddr)
	disp2.sleepFn = func(time.Duration) {}
	if err := disp2.Configure(Config{}); err != ErrPowerOnTimeout {
		t.Fatalf("expected ErrPowerOnTimeout, got %v", err)
	}
}

func TestDefaultTimings(t *testing.T) {
	tm := DefaultTimings()
	if tm.HActive != 800 || tm.VActive != 480 || tm.PCLK == 0 {
		t.Fatalf("unexpected DefaultTimings: %+v", tm)
	}
}
