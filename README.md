# Helvionics Display & Peripheral Drivers (`go.helvionics.tech/drivers`)

Out-of-tree TinyGo Pixel-compatible drivers built on `go.helvionics.tech/soc/hal`, `tinygo.org/x/drivers`, and `tinygo.org/x/drivers/pixel`.

## Packages

- `fbdisplay`: Shared generic framebuffer display renderer (`DeviceOf[T]`) backed by `hal.DSIStreamer` and caller-/board-owned framebuffers (1-buffer direct mode or 2-buffer VSYNC swap mode).
- `st7701s`: ST7701S RGB/DSI panel driver embedding `fbdisplay.DeviceOf[T]` with MCU-agnostic 3-wire 9-bit SPI initialization over `hal.OutputPin`.
