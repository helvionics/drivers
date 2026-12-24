package cat24m01

import (
	"bytes"
	"testing"
)

type mockI2CEEPROM struct {
	baseAddr uint16
	mem      [Size]byte
	txCount  int
}

func (m *mockI2CEEPROM) Tx(addr uint16, w, r []byte) error {
	m.txCount++
	if addr != m.baseAddr && addr != m.baseAddr|1 {
		return ErrWriteTimeout
	}
	bankOff := int64(addr&1) << 16
	if len(w) == 0 && len(r) == 0 {
		return nil // ACK poll
	}
	off := bankOff | int64(w[0])<<8 | int64(w[1])
	if len(r) > 0 {
		copy(r, m.mem[off:off+int64(len(r))])
		return nil
	}
	copy(m.mem[off:off+int64(len(w)-2)], w[2:])
	return nil
}

func TestReadWriteCrossBankAndPage(t *testing.T) {
	mock := &mockI2CEEPROM{baseAddr: 0x52}
	dev := New(mock, 0x52)

	// Write 300 bytes straddling the 64 KB A16 bank boundary (0xFF80..0x100AB).
	want := make([]byte, 300)
	for i := range want {
		want[i] = byte(i ^ 0x5A)
	}
	const start = int64(0xFF80)
	if n, err := dev.WriteAt(want, start); err != nil || n != len(want) {
		t.Fatalf("WriteAt: n=%d err=%v", n, err)
	}
	got := make([]byte, len(want))
	if n, err := dev.ReadAt(got, start); err != nil || n != len(want) {
		t.Fatalf("ReadAt: n=%d err=%v", n, err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("cross-bank data mismatch")
	}
}
