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
