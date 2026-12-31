# Snip

A fast Snipping Tool replacement for Windows 11. It stays in the tray, so the overlay is there the moment you press the key. One exe, about 13 MB, no installer: [download](../../releases/latest).

![Zones light up under the cursor, the wheel resizes them, a click captures, then text is read from a zone](docs/demo.gif)

- **Smart zones:** hover a panel, card, table or image and click to capture exactly that.
- **OCR and QR:** Vietnamese and English, fully offline.
- **Screen recording:** MP4, with one-click GIF export.
- **Quick markup:** pen, arrow, box, highlighter, blur, crop.

The interface is in Vietnamese only.

## Shortcuts

| Key | Action |
|---|---|
| `Win+Shift+S` | Capture to the clipboard and the Screenshots folder |
| `Win+Shift+X` | Copy the text or QR content of an area |
| `Win+Shift+R` | Start or stop recording; saved to `Videos\Screen Recordings` |

To pick an area: drag, or click the outlined zone. Scroll to grow or shrink the zone, click a title bar for the whole window, `Enter` for the whole screen, `Esc` to cancel.

A thumbnail then appears in the corner. For a capture, click its left half to draw or its right half to read text. For a recording, left plays it and right exports a GIF.

Recordings have no sound and cover one monitor. GIFs are limited to the first minute, 960 px and 12 fps.

## Install

1. Download `snip.exe` to a permanent folder and run it. It isn't code-signed, so Windows may warn you: choose `More info`, then `Run anyway`. It starts with Windows from then on.
2. Optional: right-click the tray icon, open `Cài đặt…` (Settings), click `Đổi…` next to `App chụp mặc định` and pick Snip for `MS-SCREENCLIP`. This is a fallback for when an admin window has focus or Snip isn't running.

Theme, save folder, file name pattern and startup are in the same settings page.

**Defender blocks saving?** Controlled folder access is on. Click the notification, allow `snip.exe`, then restart Snip.

**Update:** quit Snip from the tray (`Thoát`), replace the exe and run it again.

## Development

Needs [Go](https://go.dev/dl/) 1.26 or later. Tests use hidden desktops and leave your screen and clipboard alone.

```powershell
go test ./...
go build -trimpath -ldflags "-s -w -H windowsgui" -o bin/snip.exe ./cmd/snip
```

To release, bump the version in `res/info.json` and `res/app.manifest`, regenerate the `.syso`, commit, then push a matching `vX.Y.Z` tag. GitHub Actions builds and publishes it.

```powershell
wails3 generate syso -arch amd64 -icon res/icon.ico -manifest res/app.manifest -info res/info.json -out cmd/snip/rsrc_windows_amd64.syso
```

Design notes, in Vietnamese: [docs/design.md](docs/design.md).

## License

[MIT](LICENSE). Third-party licenses: [THIRD_PARTY_LICENSES.txt](THIRD_PARTY_LICENSES.txt).
