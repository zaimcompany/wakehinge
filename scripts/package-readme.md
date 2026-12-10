# WakeHinge

WakeHinge keeps your computer awake for local AI work. It runs in a native window and can also be controlled from the macOS menu bar or a supported system tray.

## Install and start

- **macOS 13 or later.** Move `WakeHinge.app` to Applications and double-click it. This build has an ad hoc signature and no Apple notarization. If macOS blocks the first launch and you trust the download, follow [Apple’s per-app approval instructions](https://support.apple.com/en-us/102445) under **System Settings → Privacy & Security**. A managed Mac may require IT approval.
- **Windows.** Extract the ZIP to a folder and double-click `WakeHinge.exe`. Windows may show a SmartScreen prompt on first launch.
- **Debian or Ubuntu.** Open the `.deb` in your software installer. Start WakeHinge from the application menu.
- **Other Linux distributions with systemd.** Extract the complete archive into a folder and open `wakehinge-gtk`. The launcher needs Python 3, GTK 3 and the PyGObject GTK bindings.

The desktop controls are in Turkish. Pick a duration or **Süresiz** (until stopped). On macOS, select **Başlat** to start. On Windows and Linux, selecting a duration starts it immediately. Use **Korumayı kapat** to stop protection.

## Close the lid

- **macOS.** Enable **Kapak kapalıyken korumaya izin ver**, approve the administrator prompt and wait for **Kapak koruması etkin** before closing the lid. macOS can keep the screen locked while work continues.
- **Windows.** Open **Windows kapak ayarı** in WakeHinge. Set the lid-close action to **Do nothing** for the power sources you use.
- **Linux.** WakeHinge requests a lid inhibitor from systemd-logind. Your desktop environment and system policy also affect what happens when the lid closes.

## Updates

Open **Güncellemeleri denetle** in the panel to check for a stable GitHub release. WakeHinge also checks at launch and daily. Choose **Güncellemeyi indir** to download the package for your device. WakeHinge checks its SHA-256 digest before offering installation. On macOS, use **Yükle ve yeniden aç** when your work is finished. On Windows and Linux the panel opens the downloaded package for you to finish installation.

## Guides and source

Read the full guide for tool connections, the local API, system requirements and troubleshooting.

The package includes `THIRD-PARTY-NOTICES.txt` for bundled components. On macOS it is in `WakeHinge.app/Contents/Resources`, and on Debian it is in `/usr/share/doc/wakehinge`.

[English guide](https://github.com/zaimcompany/wakehinge#readme) · [Türkçe kullanım kılavuzu](https://github.com/zaimcompany/wakehinge/blob/main/README.tr.md) · [Source code and MIT license](https://github.com/zaimcompany/wakehinge)
