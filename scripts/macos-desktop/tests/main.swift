import Foundation
import CryptoKit

// Exercise the real app bundle, checksum and atomic swap on a temporary volume path.
// The simulated launcher reads a marker rather than opening a desktop session.
func require(_ condition: @autoclosure () throws -> Bool, _ message: String) throws {
    if try !condition() { throw InstallFailure(message) }
}

func checkLanguagePreferences() throws {
    let suite = "com.zaimcompany.wakehinge.tests." + UUID().uuidString
    let defaults = UserDefaults(suiteName: suite)!
    defer { defaults.removePersistentDomain(forName: suite) }
    try require(AppLanguage.current(defaults: defaults, preferred: ["tr-TR"]) == .turkish, "Turkish system language was ignored")
    try require(AppLanguage.current(defaults: defaults, preferred: ["fr-FR", "tr"]) == .english, "Unsupported system language should default to English")
    AppLanguage.turkish.save(in: defaults)
    try require(AppLanguage.current(defaults: UserDefaults(suiteName: suite)!, preferred: ["en-US"]) == .turkish, "Saved Turkish choice was lost")
    AppLanguage.english.save(in: defaults)
    try require(AppLanguage.current(defaults: defaults, preferred: ["tr-TR"]) == .english, "English choice did not override the system language")
}

try checkLanguagePreferences()

let fm = FileManager.default
guard CommandLine.arguments.count == 3 else { fatalError("Expected a macOS release ZIP and version") }
let zip = URL(fileURLWithPath: CommandLine.arguments[1])
let version = CommandLine.arguments[2]
let sha = SHA256.hash(data: try Data(contentsOf: zip)).map { String(format: "%02x", $0) }.joined()
let root = fm.temporaryDirectory.resolvingSymlinksInPath().appendingPathComponent(UUID().uuidString)
try fm.createDirectory(at: root, withIntermediateDirectories: false)
defer { try? fm.removeItem(at: root) }
let app = root.appendingPathComponent("WakeHinge.app")
try fm.createDirectory(at: app, withIntermediateDirectories: false)
try Data().write(to: app.appendingPathComponent("previous"))
for ticket in [InstallTicket(latest: version, sha256: "invalid"), InstallTicket(latest: "different", sha256: sha)] {
    var rejected = false
    do { _ = try UpdateInstaller.prepare(target: app, archive: zip, ticket: ticket) }
    catch { rejected = true }
    try require(rejected, "Invalid digest or bundle version was accepted")
    try require(fm.contentsOfDirectory(atPath: root.path) == ["WakeHinge.app"], "Temporary stage leaked on error")
}
let ticket = InstallTicket(latest: version, sha256: sha)
let stage = try UpdateInstaller.prepare(target: app, archive: zip, ticket: ticket)
let candidate = stage.appendingPathComponent("WakeHinge.app")
var refused = false
do {
    try UpdateInstaller.replaceAndLaunch(target: app, candidate: candidate) { _ in
        throw InstallFailure("Simulated launch failure")
    }
} catch { refused = true }
try require(refused && fm.fileExists(atPath: app.appendingPathComponent("previous").path), "Failed launch lost the previous installation")
var launched = false
try UpdateInstaller.replaceAndLaunch(target: app, candidate: candidate) { target in
    launched = fm.isExecutableFile(atPath: target.appendingPathComponent("Contents/MacOS/launch-wakehinge").path)
}
try require(launched && fm.fileExists(atPath: candidate.appendingPathComponent("previous").path), "Swap failed to keep the previous bundle")
print("Verified macOS update staging, digest and version checks, launch path and rollback")
