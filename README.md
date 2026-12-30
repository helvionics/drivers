# Helvionics Display & Peripheral Drivers (`go.helvionics.tech/drivers`)

Out-of-tree TinyGo Pixel-compatible drivers built on `go.helvionics.tech/soc/hal`, `tinygo.org/x/drivers`, and `tinygo.org/x/drivers/pixel`.

## Packages

- `cat24m01`: ON Semiconductor CAT24M01 / CAT24M01WI 1 Mbit (128 KB) I2C EEPROM driver implementing `hal.BlockDevice` over `hal.I2C`.
- `fbdisplay`: Shared generic framebuffer display renderer (`DeviceOf[T]`) backed by `hal.DSIStreamer` and caller-/board-owned framebuffers (1-buffer direct mode or 2-buffer VSYNC swap mode). It adapts the byte order to a `hal.LittleEndianStreamer`.
- `ov5647`: OmniVision OV5647 5 MP MIPI CSI-2 camera sensor driver (Raspberry Pi Camera Module v1 / Waveshare OV5647) over `hal.I2C` (SCCB at `0x36`).
- `rpidisplay`: Official Raspberry Pi 7" Touch Display v1 (800x480, 1-lane MIPI DSI, TC358762 bridge + ATtiny I2C MCU at `0x45`) driver embedding `fbdisplay.DeviceOf[T]`.
- `st7701s`: ST7701S RGB/DSI panel driver embedding `fbdisplay.DeviceOf[T]` with MCU-agnostic 3-wire 9-bit SPI initialization over `hal.OutputPin`.
- `tca6416`: Texas Instruments TCA6416A 16-bit I2C/SMBus I/O expander driver over `hal.I2C`.
- `tpic2810`: Texas Instruments TPIC2810 8-bit I2C open-drain LED driver over `hal.I2C`.
