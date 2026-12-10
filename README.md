<p align="center"><img src="assets/brand/wakehinge.png" width="104" height="104" alt="WakeHinge app icon"></p>

# WakeHinge

[English](README.md) · [Türkçe](README.tr.md)

Keep your laptop awake while an AI agent runs, even after you step away. WakeHinge is a free, native desktop app for macOS, Windows and Linux. Choose a duration or connect a local tool so it can request protection when work starts and release it when it finishes.

**[GitHub Releases](https://github.com/zaimcompany/wakehinge/releases)** · [Website](https://zaimcompany.github.io/wakehinge/) · [MIT license](LICENSE)

## Install

Download packages appear under **Releases** when a stable version is published. Open the release, expand **Assets** and match the end of the filename to your computer.

| Platform | Download | Open |
| --- | --- | --- |
| macOS 13 or later | `macos-arm64.zip` for Apple silicon, `macos-amd64.zip` for Intel | Unzip, move **WakeHinge.app** to Applications and double-click it. |
| Windows | `windows-amd64.zip` for Intel or AMD, `windows-arm64.zip` for Arm | Extract the ZIP to a folder you intend to keep, then double-click **WakeHinge.exe**. |
| Debian or Ubuntu with systemd | `_amd64.deb` or `_arm64.deb` | Open the package with the software installer. Launch **WakeHinge** from the applications menu. |
| Other Linux desktops with systemd | `linux-amd64.tar.gz` or `linux-arm64.tar.gz` | Extract the archive and launch **wakehinge-gtk** from that folder. Requires Python 3, PyGObject and GTK 3. |

Release assets include a `SHA256SUMS` file for checking your download. Current macOS builds use ad hoc signing and have no Apple notarization. If Gatekeeper blocks the first launch and you trust the download, open **System Settings → Privacy & Security** and choose **Open Anyway** for WakeHinge. A managed Mac may require IT approval. Windows may show an unknown-publisher warning. [Apple’s guide to opening downloaded apps](https://support.apple.com/en-us/102445)

**Upgrading from Open Book?** Quit the old app before opening WakeHinge. WakeHinge imports your protection and AI signal preferences on first launch. Reconnect each tool in the new app and enable closed-lid protection again if you used it on macOS.

## Updates

WakeHinge checks the public GitHub release when the service starts and once a day while running. **Check for updates** checks immediately. The panel shows your installed version and offers the matching package when a newer stable release is available. WakeHinge contacts GitHub for release information and package downloads. It processes job signals and the local API key on your device.

Choose **Download update** to download and verify the package against the release’s SHA-256 digest. On a Mac, **Install and reopen** updates a writable copy in Applications after protected work ends and lid protection is turned off. Finder handles manual installation for other locations. On Windows, quit WakeHinge and extract the ZIP over the previous copy. On Linux, open the Debian package in your software installer, or quit and extract the portable archive over the previous copy.

## Start a session

Use the language selector in the panel to switch between English and Turkish. WakeHinge remembers your choice.

1. Pick **30 minutes**, **1 hour**, **4 hours** or **Indefinite**. On macOS, click **Start** to apply your choice. On Windows and Linux, selecting a duration starts protection immediately.
2. If you plan to close the lid, check the instructions for your OS below. On a Mac, wait until the panel says **Closed-lid protection is active**.
3. Close the panel and keep working. Reopen it from the macOS menu bar, Windows notification area or Linux applications menu. Choose **Turn protection off** to stop protection. Quitting the app also releases it.

<p><img src="docs/images/macos-panel-en.png" width="520" alt="Native macOS panel showing the sleep protection status, manual durations and AI connections"></p>

### When you close the lid

| System | What to expect |
| --- | --- |
| **macOS** | Turn on **Allow closed-lid protection** and approve the administrator prompt. This approval covers subsequent jobs while the option stays on and WakeHinge is running. During an active session, a helper temporarily changes the system sleep setting. It restores the previous setting when protection ends and arranges recovery after a crash or power loss. macOS can still lock the screen, ask for a password when you reopen it, and handle shutdown or restart. |
| **Windows** | Select **Windows lid settings** and set the lid action to **Do nothing** for the power sources you use. This Windows setting stays in effect after WakeHinge exits. Windows can ask whether to continue a normal shutdown during a job. On battery, Modern Standby systems can limit how long an app’s power request lasts. [Microsoft power requests](https://learn.microsoft.com/en-us/windows/win32/api/winbase/nf-winbase-powersetrequest) |
| **Linux** | WakeHinge asks systemd-logind to block idle sleep, sleep, shutdown and its built-in lid action during a session. Desktop environments that handle the lid themselves may require a separate power setting. System permissions also apply. [systemd-inhibit](https://www.freedesktop.org/software/systemd/man/latest/systemd-inhibit.html) |

The system still controls display brightness, screen locking and critical shutdowns. While the computer is awake, a local background job can keep running with the screen off.

## Connect an AI tool

In the panel, choose **Connect** beside **Claude Code**, **Codex** or **Gemini CLI**, then restart that tool. WakeHinge adds hooks to its user configuration. In Codex, review and trust the hooks from the app’s hook settings or the CLI’s `/hooks` menu. Reconnect after moving the WakeHinge executable. [Claude Code hooks](https://code.claude.com/docs/en/hooks) · [Codex hooks](https://learn.chatgpt.com/docs/hooks) · [Gemini CLI hooks](https://geminicli.com/docs/hooks/reference/)

Keep protection enabled and allow local AI signals. The connector sends the tool name, event and local session identifier to WakeHinge on your computer. Codex also supplies a turn identifier when available. Prompt and response content stays out of these requests. If a tool stops sending events, its request expires two hours after the last start or refresh. Disabling AI signals clears active tool requests while keeping your manual session. Disconnect a tool in the panel to remove its hooks.

For regular ChatGPT, Claude or Gemini chats, or for a tool without hooks, start a manual session.

### A prompt for your AI assistant

In **AI connections**, choose **Copy AI prompt**. Paste it into your chat and replace the text in brackets with your task. You can also copy it here.

```text
I use WakeHinge to keep my computer awake. My task is: [describe the task].

If your local tool is already connected to WakeHinge, run the task normally. Its hooks signal when work starts and ends. If you already have an authorized local WakeHinge API integration instead, create one job, renew it while working, and release it on completion, error or cancellation. Respect my choice if I turn protection off.

If you cannot signal WakeHinge from this chat, tell me before you start so I can start a manual session. Never ask me to paste an API key into chat. Only tell me protection is active if you can verify it.
```

### Connect your own script

With WakeHinge running, copy the local API key from its panel. Send requests to `http://127.0.0.1:47653` with the header `Authorization: Bearer <key>`. The key changes when the local service restarts.

| Request | Behavior |
| --- | --- |
| `POST /api/jobs` | Send `{"name":"Model training"}` with `Content-Type: application/json`. Save the `id` from the response, which also includes `expiresAt`. |
| `PUT /api/jobs/<id>` | Renew about every 10 seconds while the job runs. Each renewal extends protection for 35 seconds. |
| `DELETE /api/jobs/<id>` | Release this job when it finishes. |

A `409` response means the user disabled protection or AI signals. A `404` on renewal means that job no longer exists. A `503` means the system could not start protection.

## Development

The core is written in Go, with AppKit on macOS, Win32 on Windows and GTK on Linux. The contributor guide covers running the tests, building the release packages and checking lid behavior on hardware. [Contributing](CONTRIBUTING.md) · [Report an issue](https://github.com/zaimcompany/wakehinge/issues/new/choose) · [Report a security concern](SECURITY.md)

WakeHinge is a ZAIM.COMPANY project distributed under the MIT license. [GitHub repository](https://github.com/zaimcompany/wakehinge) · [License](LICENSE)
