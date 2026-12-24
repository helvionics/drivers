package tca6416

import "testing"

type mockTCA6416 struct {
	addr uint16
	regs [8]byte
}

func (m *mockTCA6416) Tx(addr uint16, w, r []byte) error {
	if addr != m.addr {
		return ErrInvalidPin
	}
	if len(w) == 0 && len(r) == 0 {
		return nil
	}
	reg := w[0]
	if len(r) > 0 {
		for i := range r {
			r[i] = m.regs[(int(reg)+i)%len(m.regs)]
		}
		return nil
	}
	m.regs[reg] = w[1]
	return nil
}

func TestConfigureSetGet(t *testing.T) {
	mock := &mockTCA6416{addr: AltAddress}
	mock.regs[regConfig0] = 0xFF
	mock.regs[regConfig0+1] = 0xFF

	dev := New(mock, AltAddress)
	if !dev.Connected() {
		t.Fatal("expected Connected() == true")
	}
	if err := dev.ConfigurePin(10, true); err != nil {
		t.Fatalf("ConfigurePin(10): %v", err)
	}
	cfg, err := dev.ReadConfig()
	if err != nil || cfg != 0xFBFF {
		t.Fatalf("ReadConfig() = 0x%04x (err=%v), want 0xFBFF", cfg, err)
	}
	if err := dev.Set(10, true); err != nil {
		t.Fatalf("Set(10, true): %v", err)
	}
	out, err := dev.ReadOutputs()
	if err != nil || out != (1<<10) {
		t.Fatalf("ReadOutputs() = 0x%04x (err=%v), want 0x0400", out, err)
	}
}

func TestPinSubdevice(t *testing.T) {
	mock := &mockTCA6416{addr: DefaultAddress}
	mock.regs[regConfig0] = 0xFF
	mock.regs[regConfig0+1] = 0xFF
	mock.regs[regInput0] = 1 << 3 // Simulate pin 3 input high

	dev := New(mock, DefaultAddress)

	led := dev.Pin(2)
	led.Configure(PinConfig{Mode: PinOutput})
	if mock.regs[regConfig0]&(1<<2) != 0 {
		t.Fatalf("expected pin 2 configured as output, config0=0x%02x", mock.regs[regConfig0])
	}

	led.High()
	if mock.regs[regOutput0]&(1<<2) == 0 {
		t.Fatalf("expected pin 2 high, output0=0x%02x", mock.regs[regOutput0])
	}

	led.Toggle()
	if mock.regs[regOutput0]&(1<<2) != 0 {
		t.Fatalf("expected pin 2 low after Toggle, output0=0x%02x", mock.regs[regOutput0])
	}

	led.Set(true)
	if mock.regs[regOutput0]&(1<<2) == 0 {
		t.Fatalf("expected pin 2 high after Set(true), output0=0x%02x", mock.regs[regOutput0])
	}

	led.Low()
	if mock.regs[regOutput0]&(1<<2) != 0 {
		t.Fatalf("expected pin 2 low after Low(), output0=0x%02x", mock.regs[regOutput0])
	}

	btn := dev.Pin(3)
	btn.Configure(PinConfig{Mode: PinInput})
	if !btn.Get() {
		t.Fatal("expected pin 3 Get() == true")
	}
}
