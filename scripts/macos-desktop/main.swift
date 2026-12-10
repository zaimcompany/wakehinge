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
                ?? APIError(error: "Yerel hizmet isteği tamamlayamadı.")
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
            throw APIError(error: "WakeHinge yerel hizmeti doğrulanamadı.")
        }
    }

    private func makeRequest(_ path: String) -> URLRequest {
        URLRequest(url: URL(string: origin + path)!)
    }
}

@MainActor
private final class ToolRow {
    let detail = NSTextField(labelWithString: "Kontrol ediliyor…")
    let button = NSButton(title: "Bağla", target: nil, action: nil)

    init() {
        detail.textColor = .secondaryLabelColor
        detail.font = .systemFont(ofSize: NSFont.smallSystemFontSize)
        button.bezelStyle = .rounded
        button.isEnabled = false
    }
}

@MainActor
private final class Desktop: NSObject, NSApplicationDelegate, NSTableViewDataSource, NSTableViewDelegate {
    private static let durations: [(minutes: Int, label: String, menuTitle: String)] = [
        (30, "30 dk", "30 dakika koru"),
        (60, "1 sa", "1 saat koru"),
        (240, "4 sa", "4 saat koru"),
        (0, "Süresiz", "Süresiz koru"),
    ]
    private let api = LocalClient()
    private let window = NSWindow(
        contentRect: NSRect(x: 0, y: 0, width: 576, height: 664),
        styleMask: [.titled, .closable, .miniaturizable, .resizable], backing: .buffered, defer: false
    )
    private let statusItem = NSStatusBar.system.statusItem(withLength: NSStatusItem.squareLength)
    private static let idleMenuIcon = menuIcon(active: false)
    private static let activeMenuIcon = menuIcon(active: true)
    private let contextMenu = NSMenu()
    private let titleLabel = NSTextField(labelWithString: "Hazırlanıyor…")
    private let stateDetail = NSTextField(wrappingLabelWithString: "Yerel hizmet başlatılıyor.")
    private let statusIcon = NSImageView()
    private let timerOptions = NSSegmentedControl(
        labels: Desktop.durations.map(\.label), trackingMode: .selectOne, target: nil, action: nil
    )
    private let timerButton = NSButton(title: "Başlat", target: nil, action: nil)
    private let protectionButton = NSButton(title: "Korumayı aç", target: nil, action: nil)
    private let signalsButton = NSButton(checkboxWithTitle: "Yerel yapay zekâ sinyallerine izin ver", target: nil, action: nil)
    private let lidButton = NSButton(checkboxWithTitle: "Kapak kapalıyken korumaya izin ver", target: nil, action: nil)
    private let lidDetail = NSTextField(wrappingLabelWithString: "Kapak desteği kontrol ediliyor.")
    private let feedback = NSTextField(wrappingLabelWithString: "")
    private let tokenButton = NSButton(title: "API anahtarını kopyala", target: nil, action: nil)
    private let checkButton = NSButton(title: "Güncellemeleri denetle", target: nil, action: nil)
    private let updateButton = NSButton(title: "Güncellemeyi indir", target: nil, action: nil)
    private let updateDetail = NSTextField(wrappingLabelWithString: "")
    private let versionLabel = NSTextField(labelWithString: "")
    private let reconnectButton = NSButton(title: "Hizmeti yeniden başlat", target: nil, action: nil)
    private let jobTable = NSTableView()
    private let toolDefinitions = [("claude", "Claude Code"), ("codex", "Codex"), ("gemini", "Gemini CLI")]
    private var toolRows: [String: ToolRow] = [:]
    private var tools: [Tool] = []
    private var status: Status?
    private var renderedJobs: [Job]?
    private var service: Process?
    private var serviceError: String?
    private var timer: Timer?
    private var statusPending = false
    private var controlPending = false
    private var connectorsPending = false
    private var updateStatus: UpdateStatus?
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
        format.locale = Locale(identifier: "tr_TR")
        format.timeStyle = .short
        return format
    }()

    func applicationDidFinishLaunching(_ notification: Notification) {
        buildMainMenu()
        buildWindow()
        configureStatusItem()
        render()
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
            information = "Yerel hizmet kapatılamadı. Tekrar dene."
            render()
        }
        sender.reply(toApplicationShouldTerminate: succeeded)
    }

    private func startService() {
        guard service?.isRunning != true else { return }
        serviceError = nil
        guard let binary = Bundle.main.url(forAuxiliaryExecutable: "wakehinge") else {
            serviceError = "WakeHinge hizmeti uygulama paketinde bulunamadı."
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
                    self.serviceError = "Yerel hizmet kapandı. Open Book açıksa ondan çıkıp hizmeti yeniden başlat."
                }
                self.refresh()
            }
        }
        do {
            try child.run()
            service = child
        } catch {
            serviceError = "Yerel hizmet başlatılamadı. \(error.localizedDescription)"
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
        Task {
            defer { statusPending = false }
            do {
                let latest: Status = try await api.get("/api/status")
                guard version == revision, !terminating else { return }
                guard (latest.protocolVersion ?? 0) >= 5 else {
                    status = nil
                    serviceError = latest.protecting
                        ? "Eski WakeHinge sürümünde etkin koruma var. O sürümden çıkıp hizmeti yeniden başlat."
                        : "Yerel hizmet güncelleniyor. Biraz sonra yeniden dene."
                    render()
                    return
                }
                status = latest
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
        information = ""
        render()
        Task {
            defer { controlPending = false; render() }
            do {
                status = try await api.post("/api/control", action)
            } catch {
                information = displayError(error, fallback: "Ayar uygulanamadı. Tekrar dene.")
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
        guard tool.connected || tool.available else { return }
        connectorsPending = true
        information = ""
        render()
        Task {
            do {
                let body = ToolAction(tool: tool.id, disconnect: tool.connected)
                let result: ToolResult = try await api.post("/api/connect", body)
                information = result.message
            } catch {
                information = displayError(error, fallback: "Araç bağlantısı güncellenemedi.")
            }
            connectorsPending = false
            refreshTools()
            render()
        }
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
                information = "Yerel API anahtarı panoya kopyalandı."
            } catch {
                information = displayError(error, fallback: "API anahtarı kopyalanamadı.")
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
        Task {
            defer { updateReadPending = false }
            do {
                let result: UpdateStatus = try await api.get("/api/update")
                if version == updateRevision && !terminating { receiveUpdate(result) }
            } catch {
                if version == updateRevision && !terminating {
                    updateError = displayError(error, fallback: "Güncelleme bilgisi alınamadı.")
                    render()
                }
            }
        }
    }

    private func receiveUpdate(_ result: UpdateStatus) {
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
        updateActionPending = true
        updateError = nil
        render()
        Task {
            defer { updateActionPending = false; render() }
            do {
                let result: UpdateStatus = try await api.post(path)
                if !terminating { receiveUpdate(result) }
            } catch {
                updateError = displayError(error, fallback: "Güncelleme isteği tamamlanamadı.")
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
                    updateError = "Paket doğrulanamadı. Güncellemeyi yeniden indir."
                }
            }
            return
        }
        downloadAgain = true
        updateError = "İndirilen paket bulunamadı. Güncellemeyi yeniden indir."
        render()
    }

    private func installUpdate() {
        guard !installPending, !terminating, let update = updateStatus, let latest = update.latest,
              let digest = update.sha256, let file = UpdateInstaller.archive(update.path) else {
            downloadAgain = true
            updateError = "Doğrulanmış güncelleme paketi bulunamadı. Güncellemeyi yeniden indir."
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
                guard granted.ok else { throw APIError(error: "Güncelleme için hizmet kapatılamadı.") }
                if let child = service {
                    for _ in 0..<50 where child.isRunning { try? await Task.sleep(for: .milliseconds(100)) }
                    guard !child.isRunning else { throw APIError(error: "Hizmet kapanırken güncelleme ertelendi.") }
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
                    updateError = "\(error.localizedDescription) Paketi Finder’da açıp elle kurabilirsin."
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
    private func buildWindow() {
        window.title = "WakeHinge"
        window.isReleasedWhenClosed = false
        window.contentMinSize = NSSize(width: 510, height: 642)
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

        let title = NSTextField(labelWithString: "Uyku koruması")
        title.font = .systemFont(ofSize: 26, weight: .bold)
        layout.addArrangedSubview(title)
        layout.setCustomSpacing(10, after: title)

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
        timerOptions.setAccessibilityLabel("Koruma süresi")
        configure(timerButton, #selector(startTimer))
        let timerRow = row([heading("Manuel koruma"), spacer(), timerOptions, timerButton])
        addFullWidth(timerRow, to: layout)

        configure(signalsButton, #selector(toggleSignals))
        configure(lidButton, #selector(toggleLid))
        lidDetail.font = .systemFont(ofSize: NSFont.smallSystemFontSize)
        lidDetail.textColor = .secondaryLabelColor
        layout.addArrangedSubview(signalsButton)
        layout.addArrangedSubview(lidButton)
        addFullWidth(lidDetail, to: layout)
        let screenLock = NSTextField(wrappingLabelWithString: "Arka plan işleri sürerken macOS ekranı kilitleyebilir ve parola isteyebilir.")
        screenLock.font = .systemFont(ofSize: NSFont.smallSystemFontSize)
        screenLock.textColor = .secondaryLabelColor
        layout.setCustomSpacing(4, after: lidDetail)
        addFullWidth(screenLock, to: layout)
        addFullWidth(separator(), to: layout)

        layout.addArrangedSubview(heading("Yerel görevler"))
        addFullWidth(buildJobs(), to: layout)
        addFullWidth(separator(), to: layout)

        configure(tokenButton, #selector(copyToken))
        tokenButton.toolTip = "127.0.0.1:47653 adresindeki yerel API için erişim anahtarı"
        addFullWidth(row([heading("Yapay zekâ bağlantıları"), spacer(), tokenButton]), to: layout)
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
        let updateRow = row([heading("Güncellemeler"), versionLabel, spacer(), checkButton, updateButton])
        addFullWidth(updateRow, to: layout)
        updateDetail.font = .systemFont(ofSize: NSFont.smallSystemFontSize)
        updateDetail.textColor = .secondaryLabelColor
        updateDetail.setAccessibilityLabel("Güncelleme durumu")
        addFullWidth(updateDetail, to: layout)

        feedback.font = .systemFont(ofSize: NSFont.smallSystemFontSize)
        feedback.textColor = .secondaryLabelColor
        feedback.setAccessibilityLabel("İşlem bildirimi")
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
        jobTable.setAccessibilityLabel("Etkin yerel görevler")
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
                label.toolTip = "Görev sinyalinin zaman aşımı"
            } else {
                label.stringValue = job.name
                label.toolTip = job.name
            }
        } else if !isExpiry {
            label.stringValue = status == nil ? "Görevler alınamıyor." : "Etkin görev yok."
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
            titleLabel.stringValue = "Kapatılıyor…"
            stateDetail.stringValue = "Uyku koruması sonlandırılıyor."
        } else if let status {
            if protecting {
                titleLabel.stringValue = lidActive ? "Kapak koruması etkin" : "Otomatik uyku engelleniyor"
                if status.manualIndefinite == true {
                    stateDetail.stringValue = "Süresiz koruma, sen kapatana kadar etkin."
                } else if let manualUntil = status.manualUntil.flatMap(formattedTime) {
                    stateDetail.stringValue = "Süreli koruma \(manualUntil) saatine kadar etkin."
                } else {
                    stateDetail.stringValue = "Yerel yapay zekâ görevleri sürerken otomatik uyku önleniyor."
                }
            } else if let error = status.error {
                titleLabel.stringValue = "Koruma başlatılamadı"
                stateDetail.stringValue = error
            } else if !enabled {
                titleLabel.stringValue = "Koruma kapalı"
                stateDetail.stringValue = "Otomatik korumayı açabilir veya manuel koruma başlatabilirsin."
            } else if !allowsSignals {
                titleLabel.stringValue = "Görev sinyalleri kapalı"
                stateDetail.stringValue = "Manuel koruma kullanılabilir."
            } else {
                titleLabel.stringValue = "Hazırda"
                stateDetail.stringValue = "Bağlı bir yerel görev başladığında koruma devreye girer."
            }
        } else {
            titleLabel.stringValue = serviceError == nil ? "Bağlanıyor…" : "Bağlantı yok"
            stateDetail.stringValue = serviceError ?? "Yerel hizmet bekleniyor."
        }
        statusItem.button?.toolTip = "WakeHinge · \(titleLabel.stringValue)"
        reconnectButton.isHidden = serviceError == nil || online || terminating
        reconnectButton.isEnabled = !reconnectButton.isHidden && service?.isRunning != true
        protectionButton.isEnabled = editable
        protectionButton.title = enabled ? "Korumayı kapat" : "Korumayı aç"
        timerButton.isEnabled = editable
        timerOptions.isEnabled = editable
        signalsButton.isEnabled = editable
        signalsButton.state = allowsSignals ? .on : .off
        lidButton.state = status?.lidProtection == true ? .on : .off
        let lidPending = status?.lidProtectionPending == true
        lidButton.isEnabled = editable && !lidPending && (status?.lidProtectionAvailable == true || lidButton.state == .on)
        if lidPending {
            lidDetail.stringValue = "macOS yönetici izni bekleniyor."
        } else if let lidError = status?.lidProtectionError {
            lidDetail.stringValue = lidError
        } else if status?.lidProtectionRestoring == true {
            lidDetail.stringValue = "Önceki macOS uyku ayarı geri yükleniyor…"
        } else if lidActive {
            lidDetail.stringValue = "Kapak kapalıyken uyku engelleniyor."
        } else if status?.lidProtection == true {
            lidDetail.stringValue = protecting
                ? "Kapak koruması başlatılıyor."
                : "Kapak koruması bir görev veya manuel koruma başlayınca devreye girer."
        } else if status?.lidProtectionAvailable == true {
            lidDetail.stringValue = "Kapak koruması kapalı. Açmak için macOS yönetici izni gerekir."
        } else {
            lidDetail.stringValue = online ? "Bu cihazda kapak koruması kullanılamıyor." : "Kapak desteği kontrol ediliyor."
        }
        tokenButton.isEnabled = online && !connectorsPending
        renderUpdate(online: online)
        feedback.stringValue = information
        feedback.isHidden = information.isEmpty
        for (id, _) in toolDefinitions {
            guard let toolRow = toolRows[id] else { continue }
            guard let index = tools.firstIndex(where: { $0.id == id }), online else {
                toolRow.detail.stringValue = online ? "Kontrol ediliyor…" : "Bağlantı yok"
                toolRow.button.isEnabled = false
                continue
            }
            let tool = tools[index]
            toolRow.detail.stringValue = tool.connected ? "Bağlı" : tool.available ? "" : "Bulunamadı"
            toolRow.button.title = tool.connected ? "Bağlantıyı kaldır" : "Bağla"
            toolRow.button.setAccessibilityLabel(tool.connected ? "\(tool.label) bağlantısını kaldır" : "\(tool.label) aracını bağla")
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
        versionLabel.toolTip = "Kurulu sürüm"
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
        if retry { updateButton.title = "Yeniden indir" }
        else if state == "ready" { updateButton.title = canInstall ? "Yükle ve yeniden aç" : "Finder’da göster" }
        else { updateButton.title = "Güncellemeyi indir" }
        let message: String
        switch state {
        case "checking": message = "GitHub sürümleri denetleniyor…"
        case "current": message = "Kurulu sürüm güncel."
        case "available": message = "WakeHinge \(version) güncellemesi hazır."
        case "downloading": message = "WakeHinge \(version) indiriliyor ve doğrulanıyor…"
        case "ready":
            if installPending { message = "Güncelleme yüklemeye hazırlanıyor…" }
            else if !canInstall { message = "WakeHinge \(version) indirildi. İşin bitince WakeHinge’den çık, ZIP’i aç ve uygulamayı Uygulamalar klasöründeki kopyanın üzerine taşı." }
            else if holding { message = "WakeHinge \(version) indirildi. Yüklemek için görevlerin bitmesini bekle ve etkin korumayı kapat." }
            else { message = "WakeHinge \(version) indirildi ve yüklemeye hazır." }
        case "unpublished": message = "GitHub’da henüz herkese açık bir sürüm bulunamadı."
        case "error": message = updateStatus?.message ?? "GitHub güncellemeleri denetlenemedi. Tekrar deneyebilirsin."
        default: message = online ? "Güncellemeler GitHub üzerinden denetlenir." : "Yerel hizmet bekleniyor."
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

    private func heading(_ title: String) -> NSTextField {
        let field = NSTextField(labelWithString: title)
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
        let about = NSMenuItem(title: "WakeHinge Hakkında", action: #selector(NSApplication.orderFrontStandardAboutPanel(_:)), keyEquivalent: "")
        about.target = NSApp
        applicationMenu.addItem(about)
        applicationMenu.addItem(menuItem("Güncellemeleri denetle", #selector(checkForUpdates)))
        applicationMenu.addItem(.separator())
        applicationMenu.addItem(menuItem("Pencereyi aç", #selector(showWindow), key: "o"))
        applicationMenu.addItem(.separator())
        applicationMenu.addItem(menuItem("WakeHinge’den çık", #selector(quit), key: "q"))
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
        contextMenu.addItem(menuItem("Pencereyi aç", #selector(showWindow)))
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
        let signals = menuItem("Yerel görev sinyallerine izin ver", #selector(toggleSignals))
        signals.isEnabled = allowChange
        signals.state = signalsButton.state
        contextMenu.addItem(signals)
        let lid = menuItem("Kapak kapalı koruma", #selector(toggleLid))
        lid.isEnabled = lidButton.isEnabled
        lid.state = lidButton.state
        contextMenu.addItem(lid)
        contextMenu.addItem(.separator())
        let check = menuItem("Güncellemeleri denetle", #selector(checkForUpdates))
        check.isEnabled = checkButton.isEnabled
        contextMenu.addItem(check)
        if !updateButton.isHidden {
            let update = menuItem(updateButton.title, #selector(useUpdate))
            update.isEnabled = updateButton.isEnabled
            contextMenu.addItem(update)
        }
        contextMenu.addItem(.separator())
        contextMenu.addItem(menuItem("WakeHinge’den çık", #selector(quit)))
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
