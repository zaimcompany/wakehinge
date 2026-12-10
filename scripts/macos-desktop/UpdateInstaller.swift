import AppKit
import CryptoKit
import Darwin

struct InstallFailure: LocalizedError {
    let errorDescription: String?
    let manualInstallAllowed: Bool
    init(_ message: String, manualInstallAllowed: Bool = false) {
        self.errorDescription = message
        self.manualInstallAllowed = manualInstallAllowed
    }
}

struct InstallTicket: Encodable {
    let latest: String
    let sha256: String
}

enum UpdateInstaller {
    private static let fm = FileManager.default

    static func supports(_ target: URL) -> Bool {
        let directory = target.deletingLastPathComponent().standardizedFileURL.path
        let userApps = fm.homeDirectoryForCurrentUser.appendingPathComponent("Applications").path
        return target.lastPathComponent == "WakeHinge.app"
            && (directory == "/Applications" || directory == userApps)
            && target.standardizedFileURL.path == target.resolvingSymlinksInPath().path
            && fm.isWritableFile(atPath: directory)
    }

    static func archive(_ path: String?) -> URL? {
        guard let path else { return nil }
        let directory = fm.homeDirectoryForCurrentUser.appendingPathComponent("Downloads/WakeHinge")
        let file = URL(fileURLWithPath: path).standardizedFileURL
        guard file.pathExtension == "zip",
              file.deletingLastPathComponent().resolvingSymlinksInPath().path == directory.resolvingSymlinksInPath().path,
              let values = try? file.resourceValues(forKeys: [.isSymbolicLinkKey, .isRegularFileKey]),
              values.isSymbolicLink != true, values.isRegularFile == true else { return nil }
        return file
    }

    private static func run(_ executable: String, _ args: [String]) throws {
        let task = Process()
        task.executableURL = URL(fileURLWithPath: executable)
        task.arguments = args
        task.standardInput = FileHandle.nullDevice
        task.standardOutput = FileHandle.nullDevice
        task.standardError = FileHandle.nullDevice
        try task.run()
        task.waitUntilExit()
        if task.terminationStatus != 0 { throw InstallFailure(localized("macOS could not prepare the update package.", "macOS güncelleme paketini hazırlayamadı.")) }
    }

    static func verifyArchive(_ file: URL, sha256: String) throws {
        let attributes = try file.resourceValues(forKeys: [.isRegularFileKey, .isSymbolicLinkKey, .fileSizeKey])
        guard attributes.isRegularFile == true, attributes.isSymbolicLink != true,
              let size = attributes.fileSize, size > 0, size <= 256 * 1024 * 1024 else {
            throw InstallFailure(localized("The downloaded ZIP package is invalid.", "İndirilen ZIP paketi geçersiz."))
        }
        let bytes = try Data(contentsOf: file)
        let sha = SHA256.hash(data: bytes).map { String(format: "%02x", $0) }.joined()
        guard sha == sha256 else {
            throw InstallFailure(localized("Could not verify the downloaded package. Download the update again.", "İndirilen paket doğrulanamadı. Güncellemeyi yeniden indir."))
        }
    }

    static func prepare(target: URL, archive: URL, ticket: InstallTicket) throws -> URL {
        let directory = target.deletingLastPathComponent().appendingPathComponent(".wakehinge-update-" + UUID().uuidString)
        do {
            try fm.createDirectory(at: directory, withIntermediateDirectories: false, attributes: [.posixPermissions: 0o700])
        } catch {
            throw InstallFailure(localized("Could not write to the Applications folder.", "Uygulamalar klasörüne yazılamadı."), manualInstallAllowed: true)
        }
        do {
            // Work on a private copy. The original under Downloads can change after verification.
            let copy = directory.appendingPathComponent("release.zip")
            try fm.copyItem(at: archive, to: copy)
            try verifyArchive(copy, sha256: ticket.sha256)
            try run("/usr/bin/ditto", ["-x", "-k", copy.path, directory.path])
            let app = directory.appendingPathComponent("WakeHinge.app")
            try validate(app, version: ticket.latest)
            return directory
        } catch {
            try? fm.removeItem(at: directory)
            throw error
        }
    }

    private static func validate(_ app: URL, version: String) throws {
        let info = app.appendingPathComponent("Contents/Info.plist")
        let data = try Data(contentsOf: info)
        let values = try PropertyListSerialization.propertyList(from: data, format: nil) as? [String: Any]
        guard values?["CFBundleIdentifier"] as? String == "com.zaimcompany.wakehinge",
              values?["CFBundleExecutable"] as? String == "launch-wakehinge",
              values?["CFBundleShortVersionString"] as? String == version else {
            throw InstallFailure(localized("The app identity or version did not match the expected value.", "Uygulamanın kimliği veya sürümü beklenen değerle eşleşmedi."))
        }
        for name in ["launch-wakehinge", "wakehinge"] {
            let binary = app.appendingPathComponent("Contents/MacOS/" + name)
            guard binary.resolvingSymlinksInPath().path == binary.standardizedFileURL.path,
                  fm.isExecutableFile(atPath: binary.path),
                  try binary.resourceValues(forKeys: [.isRegularFileKey]).isRegularFile == true else {
                throw InstallFailure(localized("A required app component is missing from the update.", "Güncellemede gerekli uygulama bileşeni bulunamadı."))
            }
        }
        try run("/usr/bin/codesign", ["--verify", "--strict", "--deep", app.path])
    }

    // Start the old launcher as a helper. EOF without the handshake cancels it.
    static func startHelper(directory: URL, old: String, new: String) throws -> FileHandle {
        guard let executable = Bundle.main.executableURL else { throw InstallFailure(localized("Could not find the updater.", "Güncelleyici bulunamadı.")) }
        let pipe = Pipe()
        let child = Process()
        child.executableURL = executable
        child.arguments = ["--finish-update", directory.path, old, new]
        child.standardInput = pipe
        child.standardOutput = FileHandle.nullDevice
        child.standardError = FileHandle.nullDevice
        try child.run()
        return pipe.fileHandleForWriting
    }

    static func swap(_ a: URL, _ b: URL) throws {
        guard renamex_np(a.path, b.path, UInt32(RENAME_SWAP)) == 0 else {
            throw InstallFailure(localized("macOS could not replace the app.", "macOS uygulamayı değiştiremedi."))
        }
    }

    // The two bundles always remain on the same filesystem. A failed launch
    // swaps the original back to its original path before reporting the error.
    static func replaceAndLaunch(target: URL, candidate: URL, launch: (URL) throws -> Void) throws {
        try swap(target, candidate)
        do {
            try launch(target)
        } catch {
            do { try swap(target, candidate) }
            catch { throw InstallFailure(localized("Could not restore the previous version. Both app copies were kept.", "Önceki sürüm geri taşınamadı. İki uygulama kopyası da korundu.")) }
            throw InstallFailure(localized("The new version could not open. The previous version was restored.", "Yeni sürüm açılamadı. Önceki sürüm geri yüklendi."))
        }
    }

    @MainActor static func finish(arguments: [String]) {
        let parent = getppid()
        guard arguments.count == 4, FileHandle.standardInput.readDataToEndOfFile() == Data("install".utf8) else { return }
        let target = Bundle.main.bundleURL.standardizedFileURL
        let directory = URL(fileURLWithPath: arguments[1]).standardizedFileURL
        let candidate = directory.appendingPathComponent("WakeHinge.app")
        guard supports(target), directory.deletingLastPathComponent().path == target.deletingLastPathComponent().path,
              directory.lastPathComponent.hasPrefix(".wakehinge-update-"), directory.resolvingSymlinksInPath().path == directory.path,
              let attrs = try? fm.attributesOfItem(atPath: directory.path),
              attrs[.ownerAccountID] as? UInt32 == getuid(), attrs[.posixPermissions] as? Int == 0o700 else { return }
        do {
            for _ in 0..<200 where parent != 1 && getppid() == parent { usleep(100_000) }
            guard parent == 1 || getppid() != parent else { throw InstallFailure(localized("Could not quit the previous version.", "Önceki uygulamadan çıkılamadı.")) }
            try validate(target, version: arguments[2])
            try validate(candidate, version: arguments[3])
            try replaceAndLaunch(target: target, candidate: candidate) { app in
                try run("/usr/bin/open", ["-n", app.path])
            }
            // The old bundle is a recoverable backup after the new app launches.
            if (try? fm.trashItem(at: candidate, resultingItemURL: nil)) != nil {
                try? fm.removeItem(at: directory)
            }
        } catch {
            // Preserve the staging directory on failure, especially if rollback failed.
            if parent == 1 || getppid() != parent { try? run("/usr/bin/open", [target.path]) }
            let alert = NSAlert()
            alert.messageText = localized("WakeHinge update", "WakeHinge güncellemesi")
            alert.informativeText = error.localizedDescription
            alert.addButton(withTitle: localized("OK", "Tamam"))
            alert.addButton(withTitle: localized("Show in Finder", "Finder’da göster"))
            NSApplication.shared.setActivationPolicy(.accessory)
            if alert.runModal() == .alertSecondButtonReturn {
                NSWorkspace.shared.activateFileViewerSelecting([directory])
            }
        }
    }
}
