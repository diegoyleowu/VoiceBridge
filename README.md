# VoiceBridge

**Use your phone's voice typing to type on your computer.** Scan a QR code, talk into your phone keyboard, and the text lands in whatever input box is focused on your Mac or Windows PC (ChatGPT, Claude, Antigravity, VS Code, WeChat, Notes…).

**用手机的语音输入，直接打字到电脑上。** 手机扫码，用手机键盘的麦克风说话，文字就会进入电脑上当前光标所在的输入框。

- No app on the phone – just a web page in your phone browser. 手机端不用装 App，浏览器打开即可。
- Phone voice recognition is usually much better than desktop dictation, in any language your phone keyboard supports. 沿用手机输入法自带的语音识别，中英混输都行。
- Works over your local Wi-Fi only; nothing goes through the internet. 只走局域网，不经过互联网。
- Mac and Windows. 支持 macOS 和 Windows。

## Download 下载

Grab the latest build from the [Releases](../../releases) page:

| System | File |
| --- | --- |
| Windows 10/11 (x64) | `VoiceBridge-windows-x64.zip` |
| macOS 12+ | `VoiceBridge-macos.zip` |

### Windows
1. Unzip and double-click `VoiceBridge.exe`. A tray icon appears and your browser opens a QR code.
2. The first time, Windows Firewall asks whether to allow it – tick **Private networks** and allow, otherwise the phone cannot connect.
3. SmartScreen may say "Windows protected your PC" because the app is not code-signed: click **More info → Run anyway**.

### macOS
1. Unzip, drag `VoiceBridge.app` to Applications and open it. The app is not notarized, so the first time use **right-click → Open**.
2. Allow local network access when asked.
3. Click **开启自动粘贴 · 辅助功能** and enable VoiceBridge in *System Settings → Privacy & Security → Accessibility*. Without it the text is only copied to the clipboard and you press ⌘V yourself.

## Use 使用方法

1. Connect the phone and computer to the **same Wi-Fi**.
2. Scan the QR code with the phone (tray / menu bar icon → *Pair phone*). Open the link in the phone browser.
3. Click the target input box on the computer.
4. On the phone, tap the text area, press the microphone on the phone keyboard and speak.
5. Tap **输入到电脑** to paste the text into the focused box. Tap **发送消息** to press Enter (no confirmation).

If the foreground app doesn't support automatic paste (Finder, desktop, system windows, or an elevated/administrator window on Windows), the text is just copied and you press ⌘V / Ctrl+V.

## Security 安全说明

VoiceBridge opens a small HTTP server on your LAN (port `48627`) that can paste text and press Enter on your computer, so please read this:

- The server only answers requests that carry the **random pairing code** from the QR code (header `X-Pair`), and rejects wrong `Host`/`Origin` headers.
- The QR code contains the pairing code – don't share screenshots of it. Use *Reset pairing* from the tray/menu to invalidate all phones.
- Traffic is plain HTTP on your LAN. **Only use it on Wi-Fi you trust**, not on public/shared networks.
- It never reads your screen or your files; it only writes to the clipboard and simulates ⌘V/Ctrl+V and Enter.

## Build from source 从源码构建

```bash
# Windows exe (cross-compiles from any OS with Go installed)
GOOS=windows GOARCH=amd64 go build -ldflags "-H=windowsgui -s -w" -o dist/VoiceBridge.exe ./windows

# macOS app (needs Xcode command line tools)
./mac/build.sh
```

Layout: `web/` is the phone page shared by both versions, `mac/` is the Swift menu-bar app, `windows/` is the Go tray app. GitHub Actions builds both and attaches them to a release when you push a `v*` tag.

## Contributing

Issues and pull requests are welcome – especially Linux support, a phone page translation, and tests on more Windows apps.

## License

[MIT](LICENSE)
