package tpic2810

import "testing"

type mockTPIC2810 struct {
	addr    uint16
	lastCmd uint8
	output  uint8
}

func (m *mockTPIC2810) Tx(addr uint16, w, r []byte) error {
	if addr != m.addr {
		return ErrInvalidPin
	}
	if len(w) == 2 && w[0] == cmdWriteImmediate {
		m.lastCmd = w[0]
		m.output = w[1]
	}
	return nil
}

func TestMaskAndPinSubdevice(t *testing.T) {
	mock := &mockTPIC2810{addr: 0x61}
	dev := New(mock, 0x61)

	if !dev.Connected() {
		t.Fatal("expected Connected() == true")
	}
	if err := dev.SetMask(0xAA); err != nil || mock.output != 0xAA {
		t.Fatalf("SetMask(0xAA): err=%v output=0x%02x", err, mock.output)
	}

	led0 := dev.Pin(0)
	led0.High()
	if !led0.Get() || mock.output != 0xAB {
		t.Fatalf("after High(): get=%v output=0x%02x", led0.Get(), mock.output)
	}

	led0.Toggle()
	if led0.Get() || mock.output != 0xAA {
		t.Fatalf("after Toggle(): get=%v output=0x%02x", led0.Get(), mock.output)
	}

	led1 := dev.Pin(1)
	led1.Low()
	if led1.Get() || mock.output != 0xA8 {
		t.Fatalf("after Low(): get=%v output=0x%02x", led1.Get(), mock.output)
	}
}
