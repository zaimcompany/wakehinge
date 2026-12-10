import AppKit
import CryptoKit

private struct Credentials: Decodable {
    let panelKey: String
    let token: String
}

private struct Job: Decodable, Equatable {
    let name: String
    let expiresAt: String
}

private struct Status: Decodable {
    let protocolVersion: Int?
    let enabled: Bool
    let protecting: Bool
    let signalsAllowed: Bool
    let manualUntil: String?
    let manualIndefinite: Bool?
    let jobs: [Job]
    let error: String?
    let lidProtection: Bool?
    let lidProtectionActive: Bool?
    let lidProtectionAvailable: Bool?
    let lidProtectionPending: Bool?
    let lidProtectionRestoring: Bool?
    let lidProtectionError: String?
}

private struct Control: Encodable {
    var enabled: Bool?
    var minutes: Int?
    var signalsAllowed: Bool?
    var lidProtection: Bool?
}

private struct Tool: Decodable {
    let id: String
    let label: String
    let connected: Bool
    let available: Bool
}

private struct Integration: Decodable {
    let tools: [Tool]
    let token: String?
}

private struct ToolAction: Encodable {
    let tool: String
    let disconnect: Bool
}

private struct ToolResult: Decodable {
    let message: String
}

private struct UpdateStatus: Decodable {
    let state: String
    let current: String
    let latest: String?
    let message: String?
    let path: String?
    let sha256: String?
}

private struct QuitResult: Decodable {
    let ok: Bool
}

private struct APIError: LocalizedError, Decodable {
    let error: String
    var errorDescription: String? { error }
}

private final class LocalRedirectPolicy: NSObject, URLSessionTaskDelegate {
    func urlSession(
        _ session: URLSession, task: URLSessionTask, willPerformHTTPRedirection response: HTTPURLResponse,
        newRequest request: URLRequest, completionHandler: @escaping @Sendable (URLRequest?) -> Void
    ) {
        completionHandler(nil)
    }
}

private final class LocalClient: Sendable {
    private let origin = "http://127.0.0.1:47653"
    private let session: URLSession
    private let credentialsURL = FileManager.default.homeDirectoryForCurrentUser
        .appendingPathComponent("Library/Application Support/WakeHinge/session.json")

    init() {
        let config = URLSessionConfiguration.ephemeral
        config.timeoutIntervalForRequest = 5
        config.timeoutIntervalForResource = 7
        config.requestCachePolicy = .reloadIgnoringLocalCacheData
        config.httpShouldSetCookies = false
        config.connectionProxyDictionary = [:]
        session = URLSession(configuration: config, delegate: LocalRedirectPolicy(), delegateQueue: nil)
    }

    func get<Response: Decodable>(_ path: String) async throws -> Response {
        try await request(path, method: "GET", data: nil)
    }

    func post<Response: Decodable>(_ path: String) async throws -> Response {
        try await request(path, method: "POST", data: nil)
    }

    func post<Response: Decodable>(_ path: String, _ body: some Encodable) async throws -> Response {
        try await request(path, method: "POST", data: JSONEncoder().encode(body))
    }

    private func request<Response: Decodable>(_ path: String, method: String, data: Data?) async throws -> Response {
        let credentials = try JSONDecoder().decode(Credentials.self, from: Data(contentsOf: credentialsURL))
        try await verifyPeer(token: credentials.token)
        var request = makeRequest(path)
        request.httpMethod = method
        request.setValue(credentials.panelKey, forHTTPHeaderField: "X-WakeHinge-Panel")
        if let data {
            request.setValue("application/json", forHTTPHeaderField: "Content-Type")
            request.httpBody = data
        }
        let (body, response) = try await session.data(for: request)
        guard let http = response as? HTTPURLResponse, (200..<300).contains(http.statusCode) else {
            throw (try? JSONDecoder().decode(APIError.self, from: body))
                ?? APIError(error: localized("The local service could not complete the request.", "Yerel hizmet isteği tamamlayamadı."))
        }
        return try JSONDecoder().decode(Response.self, from: body)
    }

    private func verifyPeer(token: String) async throws {
        let nonce = UUID().uuidString.lowercased().replacingOccurrences(of: "-", with: "")
        var request = makeRequest("/api/identity/\(nonce)")
        request.timeoutInterval = 1
        let (_, response) = try await session.data(for: request)
        let key = SymmetricKey(data: Data(token.utf8))
        let message = Data("WakeHinge local identity v1:\(nonce)".utf8)
        let proof = HMAC<SHA256>.authenticationCode(for: message, using: key)
            .map { String(format: "%02x", $0) }.joined()
        guard let http = response as? HTTPURLResponse, http.statusCode == 204,
              http.value(forHTTPHeaderField: "X-WakeHinge-Proof") == proof else {
            throw APIError(error: localized("The WakeHinge local service could not be verified.", "WakeHinge yerel hizmeti doğrulanamadı."))
        }
    }

    private func makeRequest(_ path: String) -> URLRequest {
        var request = URLRequest(url: URL(string: origin + path)!)
        request.setValue(AppLanguage.current().rawValue, forHTTPHeaderField: "Accept-Language")
        return request
    }
}

@MainActor
private final class ToolRow {
    let detail = NSTextField(labelWithString: localized("Checking…", "Kontrol ediliyor…"))
    let button = NSButton(title: localized("Connect", "Bağla"), target: nil, action: nil)

    init() {
        detail.textColor = .secondaryLabelColor
        detail.font = .systemFont(ofSize: NSFont.smallSystemFontSize)
        button.bezelStyle = .rounded
        button.isEnabled = false
    }
}

@MainActor
private final class Desktop: NSObject, NSApplicationDelegate, NSTableViewDataSource, NSTableViewDelegate {
    private static var durations: [(minutes: Int, label: String, menuTitle: String)] { [
        (30, localized("30 min", "30 dk"), localized("Protect for 30 minutes", "30 dakika koru")),
        (60, localized("1 hr", "1 sa"), localized("Protect for 1 hour", "1 saat koru")),
        (240, localized("4 hr", "4 sa"), localized("Protect for 4 hours", "4 saat koru")),
        (0, localized("Indefinite", "Süresiz"), localized("Protect indefinitely", "Süresiz koru")),
    ] }
    private let api = LocalClient()
    private let window = NSWindow(
        contentRect: NSRect(x: 0, y: 0, width: 604, height: 686),
        styleMask: [.titled, .closable, .miniaturizable, .resizable], backing: .buffered, defer: false
    )
    private let statusItem = NSStatusBar.system.statusItem(withLength: NSStatusItem.squareLength)
    private static let idleMenuIcon = menuIcon(active: false)
    private static let activeMenuIcon = menuIcon(active: true)
    private let contextMenu = NSMenu()
    private let languagePicker = NSPopUpButton()
    private var localizedLabels: [() -> Void] = []
    private let titleLabel = NSTextField(labelWithString: localized("Getting ready…", "Hazırlanıyor…"))
    private let stateDetail = NSTextField(wrappingLabelWithString: localized("Starting the local service.", "Yerel hizmet başlatılıyor."))
    private let statusIcon = NSImageView()
    private let timerOptions = NSSegmentedControl(
        labels: Desktop.durations.map(\.label), trackingMode: .selectOne, target: nil, action: nil
    )
    private let timerButton = NSButton(title: "", target: nil, action: nil)
    private let protectionButton = NSButton(title: "", target: nil, action: nil)
    private let signalsButton = NSButton(checkboxWithTitle: "", target: nil, action: nil)
    private let lidButton = NSButton(checkboxWithTitle: "", target: nil, action: nil)
    private let lidDetail = NSTextField(wrappingLabelWithString: localized("Checking closed-lid support.", "Kapak desteği kontrol ediliyor."))
    private let feedback = NSTextField(wrappingLabelWithString: "")
    private let tokenButton = NSButton(title: "", target: nil, action: nil)
    private let promptButton = NSButton(title: "", target: nil, action: nil)
    private let checkButton = NSButton(title: "", target: nil, action: nil)
    private let updateButton = NSButton(title: "", target: nil, action: nil)
    private let updateDetail = NSTextField(wrappingLabelWithString: "")
    private let versionLabel = NSTextField(labelWithString: "")
    private let reconnectButton = NSButton(title: "", target: nil, action: nil)
    private let jobTable = NSTableView()
    private let toolDefinitions = [("claude", "Claude Code"), ("codex", "Codex"), ("gemini", "Gemini CLI")]
    private var toolRows: [String: ToolRow] = [:]
    private var tools: [Tool] = []
    private var status: Status?
    private var statusLanguage = AppLanguage.current()
    private var renderedJobs: [Job]?
    private var service: Process?
    private var serviceError: (() -> String)?
    private var timer: Timer?
    private var statusPending = false
    private var controlPending = false
    private var connectorsPending = false
    private var updateStatus: UpdateStatus?
    private var updateLanguage = AppLanguage.current()
    private var updateReadPending = false
    private var updateActionPending = false
    private var updateRevision = 0
    private var updateError: String?
    private var lastUpdateRead = Date.distantPast
    private var installPending = false
    private var quitForUpdate = false
    private var manualInstall = false
    private var downloadAgain = false
    private var terminating = false
    private var lastToolsRefresh = Date.distantPast
    private var revision = 0
    private var information = ""
    private let isoDates: [ISO8601DateFormatter] = {
        let precise = ISO8601DateFormatter()
        precise.formatOptions = [.withInternetDateTime, .withFractionalSeconds]
        return [precise, ISO8601DateFormatter()]
    }()
    private let shortTime: DateFormatter = {
        let format = DateFormatter()
        format.timeStyle = .short
        return format
    }()

    func applicationDidFinishLaunching(_ notification: Notification) {
        buildWindow()
        refreshLanguage()
        configureStatusItem()
        startService()
        showWindow()
        timer = Timer.scheduledTimer(withTimeInterval: 1.5, repeats: true) { [weak self] _ in
            Task { @MainActor in self?.refresh() }
        }
        refresh()
    }

    func applicationShouldHandleReopen(_ sender: NSApplication, hasVisibleWindows flag: Bool) -> Bool {
        showWindow()
        return true
    }

    func applicationShouldTerminateAfterLastWindowClosed(_ sender: NSApplication) -> Bool { false }

    func applicationShouldTerminate(_ sender: NSApplication) -> NSApplication.TerminateReply {
        if quitForUpdate { return .terminateNow }
        if installPending { return .terminateCancel }
        if terminating { return .terminateLater }
        terminating = true
        render()
        let client = api
        let child = service
        let wasConnected = status != nil
        // AppKit services its modal run loop while waiting for our termination reply.
        Task.detached(priority: .userInitiated) {
            // A protected older service can refuse takeover. Only send a quit
            // request after this window has connected to a compatible service.
            let result: QuitResult? = wasConnected ? try? await client.post("/api/quit") : nil
            let stopped = result?.ok == true
            var closed = stopped || !wasConnected
            if let child, child.isRunning {
                if stopped {
                    for _ in 0..<12 where child.isRunning {
                        try? await Task.sleep(for: .milliseconds(100))
                    }
                }
                if child.isRunning { child.terminate() }
                closed = true
            }
            let shouldTerminate = closed
            RunLoop.main.perform(inModes: [.default, .modalPanel, .common]) {
                MainActor.assumeIsolated {
                    self.finishTermination(sender, succeeded: shouldTerminate)
                }
            }
        }
        return .terminateLater
    }

    private func finishTermination(_ sender: NSApplication, succeeded: Bool) {
        if succeeded {
            timer?.invalidate()
        } else {
            terminating = false
            information = localized("Could not stop the local service. Try again.", "Yerel hizmet kapatılamadı. Tekrar dene.")
            render()
        }
        sender.reply(toApplicationShouldTerminate: succeeded)
    }

    private func startService() {
        guard service?.isRunning != true else { return }
        serviceError = nil
        guard let binary = Bundle.main.url(forAuxiliaryExecutable: "wakehinge") else {
            serviceError = { localized("The WakeHinge service is missing from the app bundle.", "WakeHinge hizmeti uygulama paketinde bulunamadı.") }
            render()
            return
        }
        let child = Process()
        child.executableURL = binary
        child.arguments = ["--service", "--watch-parent"]
        child.standardInput = FileHandle.nullDevice
        child.standardOutput = FileHandle.nullDevice
        child.standardError = FileHandle.nullDevice
        child.terminationHandler = { [weak self] process in
            Task { @MainActor in
                guard let self, self.service === process else { return }
                self.service = nil
                if !self.terminating {
                    self.serviceError = { localized("The local service stopped. If Open Book is running, quit it and restart the service.", "Yerel hizmet kapandı. Open Book açıksa ondan çıkıp hizmeti yeniden başlat.") }
                }
                self.refresh()
            }
        }
        do {
            try child.run()
            service = child
        } catch {
            serviceError = { localized("Could not start the local service. \(error.localizedDescription)", "Yerel hizmet başlatılamadı. \(error.localizedDescription)") }
        }
        render()
    }

    @objc private func startAgain() {
        information = ""
        startService()
        refresh()
    }

    private func refresh() {
        guard !statusPending, !controlPending, !terminating else { return }
        statusPending = true
        let version = revision
        let language = AppLanguage.current()
        Task {
            defer { statusPending = false }
            do {
                let latest: Status = try await api.get("/api/status")
                guard version == revision, !terminating else { return }
                guard (latest.protocolVersion ?? 0) >= 5 else {
                    status = nil
                    serviceError = { latest.protecting
                        ? localized("An older version of WakeHinge is protecting this Mac. Quit it and restart the service.", "Eski WakeHinge sürümünde etkin koruma var. O sürümden çıkıp hizmeti yeniden başlat.")
                        : localized("The local service is updating. Try again shortly.", "Yerel hizmet güncelleniyor. Biraz sonra yeniden dene.") }
                    render()
                    return
                }
                status = latest
                statusLanguage = language
                serviceError = nil
                render()
                refreshUpdate()
                if window.isVisible, Date().timeIntervalSince(lastToolsRefresh) >= 15 { refreshTools() }
            } catch {
                guard version == revision, !terminating else { return }
                status = nil
                render()
            }
        }
    }

    private func apply(_ action: Control) {
        guard status != nil, !controlPending, !terminating else { return }
        revision += 1
        controlPending = true
        let language = AppLanguage.current()
        information = ""
        render()
        Task {
            defer { controlPending = false; render() }
            do {
                status = try await api.post("/api/control", action)
                statusLanguage = language
            } catch {
                guard language == AppLanguage.current() else { return }
                information = displayError(error, fallback: localized("Could not apply this setting. Try again.", "Ayar uygulanamadı. Tekrar dene."))
            }
        }
    }

    private func refreshTools() {
        guard status != nil, !connectorsPending, !terminating else { return }
        lastToolsRefresh = Date()
        connectorsPending = true
        render()
        Task {
            defer { connectorsPending = false; render() }
            let result: Integration? = try? await api.get("/api/integration")
            if let integration = result {
                tools = integration.tools
            }
        }
    }

    @objc private func openTool(_ sender: NSButton) {
        guard tools.indices.contains(sender.tag), status != nil, !connectorsPending, !terminating else { return }
        let tool = tools[sender.tag]
        let language = AppLanguage.current()
        guard tool.connected || tool.available else { return }
        connectorsPending = true
        information = ""
        render()
        Task {
            do {
                let body = ToolAction(tool: tool.id, disconnect: tool.connected)
                let result: ToolResult = try await api.post("/api/connect", body)
                if language == AppLanguage.current() { information = result.message }
            } catch {
                if language == AppLanguage.current() {
                    information = displayError(error, fallback: localized("Could not update the connection.", "Araç bağlantısı güncellenemedi."))
                }
            }
            connectorsPending = false
            refreshTools()
            render()
        }
    }

    @objc private func copyPrompt() {
        let resource = "ai-prompt-" + AppLanguage.current().rawValue
        guard let file = Bundle.main.url(forResource: resource, withExtension: "txt"),
              let prompt = try? String(contentsOf: file, encoding: .utf8), !prompt.isEmpty else {
            information = localized("Could not read the AI prompt.", "Yapay zekâ istemi okunamadı.")
            render()
            return
        }
        NSPasteboard.general.clearContents()
        if NSPasteboard.general.setString(prompt, forType: .string) {
            information = localized("AI prompt copied to the clipboard.", "Yapay zekâ istemi panoya kopyalandı.")
        } else {
            information = localized("Could not copy the AI prompt.", "Yapay zekâ istemi kopyalanamadı.")
        }
        render()
    }

    @objc private func copyToken() {
        guard status != nil, !connectorsPending, !terminating else { return }
        connectorsPending = true
        information = ""
        render()
        Task {
            defer { connectorsPending = false; render() }
            do {
                let integration: Integration = try await api.get("/api/integration?token=1")
                guard let token = integration.token, !terminating else { return }
                NSPasteboard.general.clearContents()
                NSPasteboard.general.setString(token, forType: .string)
                information = localized("Local API key copied to the clipboard.", "Yerel API anahtarı panoya kopyalandı.")
            } catch {
                information = displayError(error, fallback: localized("Could not copy the API key.", "API anahtarı kopyalanamadı."))
            }
        }
    }

    private func displayError(_ error: Error, fallback: String) -> String {
        (error as? APIError)?.error ?? fallback
    }

    private func refreshUpdate() {
        let busy = updateStatus?.state == "checking" || updateStatus?.state == "downloading"
        guard !updateReadPending, !updateActionPending,
              Date().timeIntervalSince(lastUpdateRead) >= (busy ? 1 : 15) else { return }
        updateReadPending = true
        lastUpdateRead = Date()
        let version = updateRevision
        let language = AppLanguage.current()
        Task {
            defer { updateReadPending = false }
            do {
                let result: UpdateStatus = try await api.get("/api/update")
                if version == updateRevision && !terminating { receiveUpdate(result, language: language) }
            } catch {
                if version == updateRevision && !terminating {
                    updateError = displayError(error, fallback: localized("Could not get update information.", "Güncelleme bilgisi alınamadı."))
                    render()
                }
            }
        }
    }

    private func receiveUpdate(_ result: UpdateStatus, language: AppLanguage) {
        updateLanguage = language
        if result.latest != updateStatus?.latest || result.state != "ready" {
            manualInstall = false
            downloadAgain = false
        }
        updateStatus = result
        if !manualInstall && !downloadAgain { updateError = nil }
        render()
    }

    @objc private func checkForUpdates() {
        showWindow()
        guard checkButton.isEnabled else { return }
        manualInstall = false
        downloadAgain = false
        requestUpdate("/api/update/check")
    }

    @objc private func useUpdate() {
        showWindow()
        if downloadAgain {
            downloadAgain = false
            requestUpdate("/api/update/download")
            return
        }
        switch updateStatus?.state {
        case "available", "error":
            guard updateStatus?.latest != nil else { return }
            requestUpdate("/api/update/download")
        case "ready":
            if manualInstall || !UpdateInstaller.supports(Bundle.main.bundleURL) { revealPackage() }
            else { installUpdate() }
        default: break
        }
    }

    private func requestUpdate(_ path: String) {
        guard status != nil, !terminating, !updateActionPending else { return }
        updateRevision += 1
        let language = AppLanguage.current()
        updateActionPending = true
        updateError = nil
        render()
        Task {
            defer { updateActionPending = false; render() }
            do {
                let result: UpdateStatus = try await api.post(path)
                if !terminating { receiveUpdate(result, language: language) }
            } catch {
                guard language == AppLanguage.current() else { return }
                updateError = displayError(error, fallback: localized("Could not complete the update request.", "Güncelleme isteği tamamlanamadı."))
            }
        }
    }

    private func revealPackage() {
        if let file = UpdateInstaller.archive(updateStatus?.path), let digest = updateStatus?.sha256 {
            updateActionPending = true
            render()
            Task {
                defer { updateActionPending = false; render() }
                do {
                    try await Task.detached { try UpdateInstaller.verifyArchive(file, sha256: digest) }.value
                    NSWorkspace.shared.activateFileViewerSelecting([file])
                } catch {
                    downloadAgain = true
                    updateError = localized("Could not verify the package. Download the update again.", "Paket doğrulanamadı. Güncellemeyi yeniden indir.")
                }
            }
            return
        }
        downloadAgain = true
        updateError = localized("Could not find the downloaded package. Download the update again.", "İndirilen paket bulunamadı. Güncellemeyi yeniden indir.")
        render()
    }

    private func installUpdate() {
        guard !installPending, !terminating, let update = updateStatus, let latest = update.latest,
              let digest = update.sha256, let file = UpdateInstaller.archive(update.path) else {
            downloadAgain = true
            updateError = localized("Could not find a verified update package. Download the update again.", "Doğrulanmış güncelleme paketi bulunamadı. Güncellemeyi yeniden indir.")
            render()
            return
        }
        installPending = true
        updateError = nil
        let target = Bundle.main.bundleURL
        let ticket = InstallTicket(latest: latest, sha256: digest)
        render()
        Task {
            var directory: URL?
            var handshake: FileHandle?
            defer {
                try? handshake?.close()
                if !quitForUpdate, let directory { try? FileManager.default.removeItem(at: directory) }
                installPending = false
                render()
            }
            do {
                let stage = try await Task.detached(priority: .userInitiated) {
                    try UpdateInstaller.prepare(target: target, archive: file, ticket: ticket)
                }.value
                directory = stage
                let writer = try UpdateInstaller.startHelper(directory: stage, old: update.current, new: latest)
                handshake = writer
                // The service checks the current work and the asset again, atomically.
                let granted: QuitResult = try await api.post("/api/update/quit-if-idle", ticket)
                guard granted.ok else { throw APIError(error: localized("Could not stop the service to install the update.", "Güncelleme için hizmet kapatılamadı.")) }
                if let child = service {
                    for _ in 0..<50 where child.isRunning { try? await Task.sleep(for: .milliseconds(100)) }
                    guard !child.isRunning else { throw APIError(error: localized("The update was postponed while the service was stopping.", "Hizmet kapanırken güncelleme ertelendi.")) }
                }
                try writer.write(contentsOf: Data("install".utf8))
                try writer.close()
                handshake = nil
                quitForUpdate = true
                NSApp.terminate(nil)
            } catch {
                if let failure = error as? APIError {
                    updateError = failure.error
                } else if (error as? InstallFailure)?.manualInstallAllowed == true {
                    manualInstall = true
                    updateError = localized("\(error.localizedDescription) Open the package in Finder to install it manually.", "\(error.localizedDescription) Paketi Finder’da açıp elle kurabilirsin.")
                } else {
                    downloadAgain = true
                    updateError = error.localizedDescription
                }
                if service?.isRunning != true && status == nil { startService() }
            }
        }
    }

    @objc private func startTimer() {
        let selection = timerOptions.selectedSegment
        guard Self.durations.indices.contains(selection) else { return }
        apply(Control(minutes: Self.durations[selection].minutes))
    }

    @objc private func startTimerFromMenu(_ sender: NSMenuItem) {
        apply(Control(minutes: sender.tag))
    }

    @objc private func toggleProtection() {
        if let status { apply(Control(enabled: !status.enabled)) }
    }

    @objc private func toggleSignals() {
        if let status { apply(Control(signalsAllowed: !status.signalsAllowed)) }
    }

    @objc private func toggleLid() {
        if let status { apply(Control(lidProtection: status.lidProtection != true)) }
    }

    @objc private func quit() { NSApp.terminate(nil) }
}

extension Desktop {
    @objc private func changeLanguage() {
        let index = languagePicker.indexOfSelectedItem
        guard AppLanguage.allCases.indices.contains(index) else { return }
        let language = AppLanguage.allCases[index]
        guard language != AppLanguage.current() else { return }
        language.save()
        revision += 1
        updateRevision += 1
        information = ""
        updateError = nil
        lastUpdateRead = .distantPast
        refreshLanguage()
        refresh()
    }

    private func refreshLanguage() {
        let language = AppLanguage.current()
        languagePicker.selectItem(withTitle: language.name)
        shortTime.locale = Locale(identifier: language.rawValue)
        for apply in localizedLabels { apply() }
        for (index, duration) in Self.durations.enumerated() {
            timerOptions.setLabel(duration.label, forSegment: index)
        }
        promptButton.title = localized("Copy AI prompt", "Yapay zekâ için istemi kopyala")
        timerButton.title = localized("Start", "Başlat")
        signalsButton.title = localized("Allow local AI signals", "Yerel yapay zekâ sinyallerine izin ver")
        lidButton.title = localized("Allow closed-lid protection", "Kapak kapalıyken korumaya izin ver")
        tokenButton.title = localized("Copy API key", "API anahtarını kopyala")
        checkButton.title = localized("Check for updates", "Güncellemeleri denetle")
        reconnectButton.title = localized("Restart service", "Hizmeti yeniden başlat")
        timerOptions.setAccessibilityLabel(localized("Protection duration", "Koruma süresi"))
        tokenButton.toolTip = localized("Access key for the local API at 127.0.0.1:47653", "127.0.0.1:47653 adresindeki yerel API için erişim anahtarı")
        updateDetail.setAccessibilityLabel(localized("Update status", "Güncelleme durumu"))
        feedback.setAccessibilityLabel(localized("Action feedback", "İşlem bildirimi"))
        jobTable.setAccessibilityLabel(localized("Active local jobs", "Etkin yerel görevler"))
        buildMainMenu()
        jobTable.reloadData()
        render()
    }

    private func buildWindow() {
        window.title = "WakeHinge"
        window.isReleasedWhenClosed = false
        window.contentMinSize = NSSize(width: 580, height: 666)
        window.center()

        let container = NSView()
        window.contentView = container
        let layout = NSStackView()
        layout.orientation = .vertical
        layout.alignment = .leading
        layout.spacing = 9
        layout.translatesAutoresizingMaskIntoConstraints = false
        container.addSubview(layout)
        NSLayoutConstraint.activate([
            layout.topAnchor.constraint(equalTo: container.topAnchor, constant: 18),
            layout.leadingAnchor.constraint(equalTo: container.leadingAnchor, constant: 22),
            layout.trailingAnchor.constraint(equalTo: container.trailingAnchor, constant: -22),
            layout.bottomAnchor.constraint(lessThanOrEqualTo: container.bottomAnchor, constant: -14),
        ])

        let title = NSTextField(labelWithString: "")
        title.font = .systemFont(ofSize: 26, weight: .bold)
        localizedLabels.append { title.stringValue = localized("Sleep protection", "Uyku koruması") }
        languagePicker.addItems(withTitles: AppLanguage.allCases.map(\.name))
        languagePicker.target = self
        languagePicker.action = #selector(changeLanguage)
        languagePicker.setAccessibilityLabel("Language / Dil")
        let languageLabel = NSTextField(labelWithString: "Language / Dil")
        let header = row([title, spacer(), languageLabel, languagePicker])
        addFullWidth(header, to: layout)
        layout.setCustomSpacing(10, after: header)

        titleLabel.font = .systemFont(ofSize: 19, weight: .semibold)
        stateDetail.font = .systemFont(ofSize: NSFont.systemFontSize)
        stateDetail.textColor = .secondaryLabelColor
        statusIcon.symbolConfiguration = .init(pointSize: 25, weight: .regular)
        statusIcon.imageScaling = .scaleProportionallyDown
        statusIcon.widthAnchor.constraint(equalToConstant: 34).isActive = true
        statusIcon.heightAnchor.constraint(equalToConstant: 34).isActive = true
        statusIcon.setAccessibilityElement(false)
        configure(protectionButton, #selector(toggleProtection))
        protectionButton.bezelStyle = .rounded
        protectionButton.widthAnchor.constraint(greaterThanOrEqualToConstant: 120).isActive = true
        let statusHeader = row([statusIcon, titleLabel, spacer(), protectionButton])
        addFullWidth(statusHeader, to: layout)
        addFullWidth(stateDetail, to: layout)

        reconnectButton.isHidden = true
        configure(reconnectButton, #selector(startAgain))
        layout.addArrangedSubview(reconnectButton)
        layout.setCustomSpacing(11, after: reconnectButton)
        addFullWidth(separator(), to: layout)

        timerOptions.selectedSegment = 0
        configure(timerButton, #selector(startTimer))
        let timerRow = row([heading(localized("Manual protection", "Manuel koruma")), spacer(), timerOptions, timerButton])
        addFullWidth(timerRow, to: layout)

        configure(signalsButton, #selector(toggleSignals))
        configure(lidButton, #selector(toggleLid))
        lidDetail.font = .systemFont(ofSize: NSFont.smallSystemFontSize)
        lidDetail.textColor = .secondaryLabelColor
        layout.addArrangedSubview(signalsButton)
        layout.addArrangedSubview(lidButton)
        addFullWidth(lidDetail, to: layout)
        let screenLock = NSTextField(wrappingLabelWithString: "")
        localizedLabels.append { screenLock.stringValue = localized("macOS may lock the screen and ask for your password while background jobs continue.", "Arka plan işleri sürerken macOS ekranı kilitleyebilir ve parola isteyebilir.") }
        screenLock.font = .systemFont(ofSize: NSFont.smallSystemFontSize)
        screenLock.textColor = .secondaryLabelColor
        layout.setCustomSpacing(4, after: lidDetail)
        addFullWidth(screenLock, to: layout)
        addFullWidth(separator(), to: layout)

        layout.addArrangedSubview(heading(localized("Local jobs", "Yerel görevler")))
        addFullWidth(buildJobs(), to: layout)
        addFullWidth(separator(), to: layout)

        configure(tokenButton, #selector(copyToken))
        promptButton.target = self
        promptButton.action = #selector(copyPrompt)
        addFullWidth(row([heading(localized("AI connections", "Yapay zekâ bağlantıları")), spacer(), promptButton, tokenButton]), to: layout)
        for (id, name) in toolDefinitions {
            let toolRow = ToolRow()
            toolRows[id] = toolRow
            configure(toolRow.button, #selector(openTool(_:)))
            toolRow.button.widthAnchor.constraint(equalToConstant: 126).isActive = true
            let nameLabel = NSTextField(labelWithString: name)
            let line = row([nameLabel, spacer(), toolRow.detail, toolRow.button])
            addFullWidth(line, to: layout)
        }

        addFullWidth(separator(), to: layout)
        configure(checkButton, #selector(checkForUpdates))
        configure(updateButton, #selector(useUpdate))
        versionLabel.font = .systemFont(ofSize: NSFont.smallSystemFontSize)
        versionLabel.textColor = .secondaryLabelColor
        let updateRow = row([heading(localized("Updates", "Güncellemeler")), versionLabel, spacer(), checkButton, updateButton])
        addFullWidth(updateRow, to: layout)
        updateDetail.font = .systemFont(ofSize: NSFont.smallSystemFontSize)
        updateDetail.textColor = .secondaryLabelColor
        addFullWidth(updateDetail, to: layout)

        feedback.font = .systemFont(ofSize: NSFont.smallSystemFontSize)
        feedback.textColor = .secondaryLabelColor
        feedback.isHidden = true
        addFullWidth(feedback, to: layout)
    }

    private func buildJobs() -> NSScrollView {
        let scroll = NSScrollView()
        scroll.documentView = jobTable
        scroll.hasVerticalScroller = true
        scroll.autohidesScrollers = true
        scroll.borderType = .bezelBorder
        scroll.heightAnchor.constraint(equalToConstant: 62).isActive = true

        jobTable.delegate = self
        jobTable.dataSource = self
        jobTable.headerView = nil
        jobTable.style = .plain
        jobTable.rowHeight = 24
        jobTable.selectionHighlightStyle = .none
        jobTable.usesAlternatingRowBackgroundColors = true
        jobTable.columnAutoresizingStyle = .firstColumnOnlyAutoresizingStyle
        let name = NSTableColumn(identifier: NSUserInterfaceItemIdentifier("name"))
        name.minWidth = 250
        name.resizingMask = .autoresizingMask
        let expires = NSTableColumn(identifier: NSUserInterfaceItemIdentifier("expires"))
        expires.width = 80
        jobTable.addTableColumn(name)
        jobTable.addTableColumn(expires)
        return scroll
    }

    func numberOfRows(in tableView: NSTableView) -> Int { max(status?.jobs.count ?? 0, 1) }

    func tableView(_ tableView: NSTableView, viewFor column: NSTableColumn?, row index: Int) -> NSView? {
        let jobs = status?.jobs ?? []
        let isExpiry = column?.identifier.rawValue == "expires"
        let label = NSTextField(labelWithString: "")
        label.lineBreakMode = .byTruncatingTail
        if jobs.indices.contains(index) {
            let job = jobs[index]
            if isExpiry {
                label.stringValue = formattedTime(job.expiresAt) ?? ""
                label.textColor = .secondaryLabelColor
                label.alignment = .center
                label.toolTip = localized("Job signal expiry time", "Görev sinyalinin zaman aşımı")
            } else {
                label.stringValue = job.name
                label.toolTip = job.name
            }
        } else if !isExpiry {
            label.stringValue = status == nil ? localized("Jobs unavailable.", "Görevler alınamıyor.") : localized("No active jobs.", "Etkin görev yok.")
            label.textColor = .secondaryLabelColor
        }
        return label
    }

    private func render() {
        let online = status != nil && !terminating
        let protecting = status?.protecting == true
        let enabled = status?.enabled == true
        let allowsSignals = status?.signalsAllowed == true
        let lidActive = status?.lidProtectionActive == true && status?.lidProtectionRestoring != true
        let editable = online && !controlPending && !installPending
        let symbol = protecting ? "bolt.circle.fill" : "bolt.circle"
        statusIcon.image = NSImage(systemSymbolName: symbol, accessibilityDescription: nil)
        statusIcon.contentTintColor = protecting ? .systemGreen : .secondaryLabelColor
        statusItem.button?.image = protecting ? Self.activeMenuIcon : Self.idleMenuIcon

        if terminating {
            titleLabel.stringValue = localized("Quitting…", "Kapatılıyor…")
            stateDetail.stringValue = localized("Ending sleep protection.", "Uyku koruması sonlandırılıyor.")
        } else if let status {
            if protecting {
                titleLabel.stringValue = lidActive ? localized("Closed-lid protection is active", "Kapak koruması etkin") : localized("Preventing idle sleep", "Otomatik uyku engelleniyor")
                if status.manualIndefinite == true {
                    stateDetail.stringValue = localized("Indefinite protection stays on until you turn it off.", "Süresiz koruma, sen kapatana kadar etkin.")
                } else if let manualUntil = status.manualUntil.flatMap(formattedTime) {
                    stateDetail.stringValue = localized("Timed protection is active until \(manualUntil).", "Süreli koruma \(manualUntil) saatine kadar etkin.")
                } else {
                    stateDetail.stringValue = localized("Preventing idle sleep while local AI jobs run.", "Yerel yapay zekâ görevleri sürerken otomatik uyku önleniyor.")
                }
            } else if let error = status.error {
                titleLabel.stringValue = localized("Could not start protection", "Koruma başlatılamadı")
                stateDetail.stringValue = statusLanguage == AppLanguage.current() ? error : localized("Refreshing protection details…", "Koruma bilgileri yenileniyor…")
            } else if !enabled {
                titleLabel.stringValue = localized("Protection is off", "Koruma kapalı")
                stateDetail.stringValue = localized("Turn on automatic protection or start manual protection.", "Otomatik korumayı açabilir veya manuel koruma başlatabilirsin.")
            } else if !allowsSignals {
                titleLabel.stringValue = localized("Job signals are off", "Görev sinyalleri kapalı")
                stateDetail.stringValue = localized("Manual protection is available.", "Manuel koruma kullanılabilir.")
            } else {
                titleLabel.stringValue = localized("Ready", "Hazırda")
                stateDetail.stringValue = localized("Protection starts when a connected local job begins.", "Bağlı bir yerel görev başladığında koruma devreye girer.")
            }
        } else {
            titleLabel.stringValue = serviceError == nil ? localized("Connecting…", "Bağlanıyor…") : localized("Disconnected", "Bağlantı yok")
            stateDetail.stringValue = serviceError?() ?? localized("Waiting for the local service.", "Yerel hizmet bekleniyor.")
        }
        statusItem.button?.toolTip = "WakeHinge · \(titleLabel.stringValue)"
        reconnectButton.isHidden = serviceError == nil || online || terminating
        reconnectButton.isEnabled = !reconnectButton.isHidden && service?.isRunning != true
        protectionButton.isEnabled = editable
        protectionButton.title = enabled ? localized("Turn protection off", "Korumayı kapat") : localized("Turn protection on", "Korumayı aç")
        timerButton.isEnabled = editable
        timerOptions.isEnabled = editable
        signalsButton.isEnabled = editable
        signalsButton.state = allowsSignals ? .on : .off
        lidButton.state = status?.lidProtection == true ? .on : .off
        let lidPending = status?.lidProtectionPending == true
        lidButton.isEnabled = editable && !lidPending && (status?.lidProtectionAvailable == true || lidButton.state == .on)
        if lidPending {
            lidDetail.stringValue = localized("Waiting for macOS administrator approval.", "macOS yönetici izni bekleniyor.")
        } else if let lidError = status?.lidProtectionError {
            lidDetail.stringValue = statusLanguage == AppLanguage.current() ? lidError : localized("Refreshing closed-lid details…", "Kapak koruması bilgileri yenileniyor…")
        } else if status?.lidProtectionRestoring == true {
            lidDetail.stringValue = localized("Restoring the previous macOS sleep setting…", "Önceki macOS uyku ayarı geri yükleniyor…")
        } else if lidActive {
            lidDetail.stringValue = localized("Sleep is prevented while the lid is closed.", "Kapak kapalıyken uyku engelleniyor.")
        } else if status?.lidProtection == true {
            lidDetail.stringValue = protecting
                ? localized("Starting closed-lid protection.", "Kapak koruması başlatılıyor.")
                : localized("Closed-lid protection starts when a job or manual protection starts.", "Kapak koruması bir görev veya manuel koruma başlayınca devreye girer.")
        } else if status?.lidProtectionAvailable == true {
            lidDetail.stringValue = localized("Closed-lid protection is off. Turning it on requires macOS administrator approval.", "Kapak koruması kapalı. Açmak için macOS yönetici izni gerekir.")
        } else {
            lidDetail.stringValue = online ? localized("Closed-lid protection is unavailable on this device.", "Bu cihazda kapak koruması kullanılamıyor.") : localized("Checking closed-lid support.", "Kapak desteği kontrol ediliyor.")
        }
        tokenButton.isEnabled = online && !connectorsPending
        renderUpdate(online: online)
        feedback.stringValue = information
        feedback.isHidden = information.isEmpty
        for (id, _) in toolDefinitions {
            guard let toolRow = toolRows[id] else { continue }
            guard let index = tools.firstIndex(where: { $0.id == id }), online else {
                toolRow.button.title = localized("Connect", "Bağla")
                toolRow.button.setAccessibilityLabel(nil)
                toolRow.detail.stringValue = online ? localized("Checking…", "Kontrol ediliyor…") : localized("Disconnected", "Bağlantı yok")
                toolRow.button.isEnabled = false
                continue
            }
            let tool = tools[index]
            toolRow.detail.stringValue = tool.connected ? localized("Connected", "Bağlı") : tool.available ? "" : localized("Not found", "Bulunamadı")
            toolRow.button.title = tool.connected ? localized("Disconnect", "Bağlantıyı kaldır") : localized("Connect", "Bağla")
            toolRow.button.setAccessibilityLabel(tool.connected ? localized("Disconnect \(tool.label)", "\(tool.label) bağlantısını kaldır") : localized("Connect \(tool.label)", "\(tool.label) aracını bağla"))
            toolRow.button.tag = index
            toolRow.button.isEnabled = !connectorsPending && (tool.connected || tool.available)
        }
        if renderedJobs != status?.jobs {
            renderedJobs = status?.jobs
            jobTable.reloadData()
        }
    }

    private func renderUpdate(online: Bool) {
        let current = updateStatus?.current ?? Bundle.main.object(forInfoDictionaryKey: "CFBundleShortVersionString") as? String
        versionLabel.stringValue = current.map { "v" + $0 } ?? ""
        versionLabel.toolTip = localized("Installed version", "Kurulu sürüm")
        let state = updateStatus?.state
        let version = updateStatus?.latest ?? ""
        let canInstall = !manualInstall && UpdateInstaller.supports(Bundle.main.bundleURL)
        let retry = (state == "error" && updateStatus?.latest != nil) || downloadAgain
        let holding = status?.protecting == true || status?.lidProtection == true || status?.lidProtectionPending == true
            || status?.lidProtectionRestoring == true || !(status?.jobs.isEmpty ?? true)
        checkButton.isEnabled = online && !installPending && !updateActionPending && state != "checking" && state != "downloading"
        updateButton.isHidden = state != "available" && state != "ready" && !retry
        updateButton.isEnabled = online && !installPending && !updateActionPending && !updateButton.isHidden
            && !(state == "ready" && !retry && canInstall && holding)
        if retry { updateButton.title = localized("Download again", "Yeniden indir") }
        else if state == "ready" { updateButton.title = canInstall ? localized("Install and reopen", "Yükle ve yeniden aç") : localized("Show in Finder", "Finder’da göster") }
        else { updateButton.title = localized("Download update", "Güncellemeyi indir") }
        let message: String
        switch state {
        case "checking": message = localized("Checking GitHub releases…", "GitHub sürümleri denetleniyor…")
        case "current": message = localized("You have the latest version.", "Kurulu sürüm güncel.")
        case "available": message = localized("WakeHinge \(version) is available.", "WakeHinge \(version) güncellemesi hazır.")
        case "downloading": message = localized("Downloading and verifying WakeHinge \(version)…", "WakeHinge \(version) indiriliyor ve doğrulanıyor…")
        case "ready":
            if installPending { message = localized("Preparing to install the update…", "Güncelleme yüklemeye hazırlanıyor…") }
            else if !canInstall { message = localized("WakeHinge \(version) is downloaded. When you are ready, quit WakeHinge, unzip the package and replace the app in Applications.", "WakeHinge \(version) indirildi. İşin bitince WakeHinge’den çık, ZIP’i aç ve uygulamayı Uygulamalar klasöründeki kopyanın üzerine taşı.") }
            else if holding { message = localized("WakeHinge \(version) is downloaded. To install it, wait for jobs to finish and turn off protection.", "WakeHinge \(version) indirildi. Yüklemek için görevlerin bitmesini bekle ve etkin korumayı kapat.") }
            else { message = localized("WakeHinge \(version) is downloaded and ready to install.", "WakeHinge \(version) indirildi ve yüklemeye hazır.") }
        case "unpublished": message = localized("No public release was found on GitHub.", "GitHub’da henüz herkese açık bir sürüm bulunamadı.")
        case "error":
            let detail = updateLanguage == AppLanguage.current() ? updateStatus?.message : nil
            message = detail ?? localized("Could not check GitHub for updates. Try again.", "GitHub güncellemeleri denetlenemedi. Tekrar deneyebilirsin.")
        default: message = online ? localized("Updates are checked on GitHub.", "Güncellemeler GitHub üzerinden denetlenir.") : localized("Waiting for the local service.", "Yerel hizmet bekleniyor.")
        }
        updateDetail.stringValue = updateError ?? message
    }

    private func formattedTime(_ value: String) -> String? {
        isoDates.lazy.compactMap { $0.date(from: value) }.first.map(shortTime.string(from:))
    }

    private func addFullWidth(_ view: NSView, to layout: NSStackView) {
        layout.addArrangedSubview(view)
        view.widthAnchor.constraint(equalTo: layout.widthAnchor).isActive = true
    }

    private func row(_ views: [NSView]) -> NSStackView {
        let row = NSStackView(views: views)
        row.orientation = .horizontal
        row.alignment = .centerY
        row.spacing = 9
        return row
    }

    private func spacer() -> NSView {
        let view = NSView()
        view.setContentHuggingPriority(.defaultLow, for: .horizontal)
        return view
    }

    private func separator() -> NSBox {
        let box = NSBox()
        box.boxType = .separator
        return box
    }

    private func heading(_ title: @autoclosure @escaping () -> String) -> NSTextField {
        let field = NSTextField(labelWithString: "")
        localizedLabels.append { field.stringValue = title() }
        field.font = .systemFont(ofSize: NSFont.systemFontSize, weight: .semibold)
        return field
    }

    private func configure(_ button: NSButton, _ action: Selector) {
        button.target = self
        button.action = action
        button.isEnabled = false
    }

    @objc private func showWindow() {
        if #available(macOS 14.0, *) { NSApp.activate() } else { NSApp.activate(ignoringOtherApps: true) }
        if window.isMiniaturized { window.deminiaturize(nil) }
        window.makeKeyAndOrderFront(nil)
        refresh()
    }

    private func buildMainMenu() {
        let main = NSMenu()
        let application = NSMenuItem()
        let applicationMenu = NSMenu(title: "WakeHinge")
        let about = NSMenuItem(title: localized("About WakeHinge", "WakeHinge Hakkında"), action: #selector(NSApplication.orderFrontStandardAboutPanel(_:)), keyEquivalent: "")
        about.target = NSApp
        applicationMenu.addItem(about)
        applicationMenu.addItem(menuItem(localized("Check for updates", "Güncellemeleri denetle"), #selector(checkForUpdates)))
        applicationMenu.addItem(.separator())
        applicationMenu.addItem(menuItem(localized("Open window", "Pencereyi aç"), #selector(showWindow), key: "o"))
        applicationMenu.addItem(.separator())
        applicationMenu.addItem(menuItem(localized("Quit WakeHinge", "WakeHinge’den çık"), #selector(quit), key: "q"))
        application.submenu = applicationMenu
        main.addItem(application)
        NSApp.mainMenu = main
    }

    private static func menuIcon(active: Bool) -> NSImage {
        let image = NSImage(size: NSSize(width: 20, height: 18), flipped: false) { _ in
            NSColor.black.setFill()
            let hinge = NSBezierPath()
            hinge.move(to: NSPoint(x: 2, y: 4))
            hinge.line(to: NSPoint(x: 2, y: 6.5))
            hinge.line(to: NSPoint(x: 13.5, y: 15))
            hinge.line(to: NSPoint(x: 15.5, y: 14))
            hinge.line(to: NSPoint(x: 15.5, y: 12.5))
            hinge.line(to: NSPoint(x: 7, y: 6.5))
            hinge.line(to: NSPoint(x: 18.5, y: 6.5))
            hinge.line(to: NSPoint(x: 18.5, y: 5))
            hinge.line(to: NSPoint(x: 17, y: 3.5))
            hinge.close()
            hinge.fill()
            if active {
                NSBezierPath(ovalIn: NSRect(x: 15, y: 8.4, width: 3, height: 3)).fill()
            }
            return true
        }
        image.isTemplate = true
        image.accessibilityDescription = "WakeHinge"
        return image
    }

    private func configureStatusItem() {
        guard let button = statusItem.button else { return }
        button.target = self
        button.action = #selector(statusClick(_:))
        button.sendAction(on: [.leftMouseUp, .rightMouseUp])
    }

    @objc private func statusClick(_ sender: NSStatusBarButton) {
        let event = NSApp.currentEvent
        if event?.type == .rightMouseUp || event?.modifierFlags.contains(.control) == true {
            updateContextMenu()
            contextMenu.popUp(positioning: nil, at: NSPoint(x: 0, y: sender.bounds.minY), in: sender)
        } else {
            showWindow()
        }
    }

    private func updateContextMenu() {
        contextMenu.autoenablesItems = false
        contextMenu.removeAllItems()
        contextMenu.addItem(menuItem(localized("Open window", "Pencereyi aç"), #selector(showWindow)))
        let indicator = NSMenuItem(title: titleLabel.stringValue, action: nil, keyEquivalent: "")
        indicator.isEnabled = false
        contextMenu.addItem(indicator)
        contextMenu.addItem(.separator())
        let allowChange = status != nil && !terminating && !controlPending
        for duration in Self.durations {
            let timer = menuItem(duration.menuTitle, #selector(startTimerFromMenu(_:)))
            timer.tag = duration.minutes
            timer.isEnabled = allowChange
            contextMenu.addItem(timer)
        }
        let protection = menuItem(protectionButton.title, #selector(toggleProtection))
        protection.isEnabled = allowChange
        contextMenu.addItem(protection)
        let signals = menuItem(localized("Allow local job signals", "Yerel görev sinyallerine izin ver"), #selector(toggleSignals))
        signals.isEnabled = allowChange
        signals.state = signalsButton.state
        contextMenu.addItem(signals)
        let lid = menuItem(localized("Closed-lid protection", "Kapak kapalı koruma"), #selector(toggleLid))
        lid.isEnabled = lidButton.isEnabled
        lid.state = lidButton.state
        contextMenu.addItem(lid)
        contextMenu.addItem(.separator())
        let check = menuItem(localized("Check for updates", "Güncellemeleri denetle"), #selector(checkForUpdates))
        check.isEnabled = checkButton.isEnabled
        contextMenu.addItem(check)
        if !updateButton.isHidden {
            let update = menuItem(updateButton.title, #selector(useUpdate))
            update.isEnabled = updateButton.isEnabled
            contextMenu.addItem(update)
        }
        contextMenu.addItem(.separator())
        contextMenu.addItem(menuItem(localized("Quit WakeHinge", "WakeHinge’den çık"), #selector(quit)))
    }

    private func menuItem(_ title: String, _ action: Selector, key: String = "") -> NSMenuItem {
        let item = NSMenuItem(title: title, action: action, keyEquivalent: key)
        item.target = self
        return item
    }
}

MainActor.assumeIsolated {
    let args = Array(CommandLine.arguments.dropFirst())
    if args.first == "--finish-update" {
        UpdateInstaller.finish(arguments: args)
    } else {
        let app = NSApplication.shared
        let desktop = Desktop()
        app.delegate = desktop
        app.setActivationPolicy(.regular)
        withExtendedLifetime(desktop) { app.run() }
    }
}
