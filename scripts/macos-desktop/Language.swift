import Foundation

enum AppLanguage: String, CaseIterable {
    case english = "en"
    case turkish = "tr"

    var name: String { self == .english ? "English" : "Türkçe" }

    static func current(defaults: UserDefaults = .standard, preferred: @autoclosure () -> [String] = Locale.preferredLanguages) -> Self {
        if let stored = defaults.string(forKey: "interfaceLanguage"), let language = Self(rawValue: stored) {
            return language
        }
        let first = preferred().first ?? "en"
        return Locale(identifier: first).language.languageCode?.identifier == "tr" ? .turkish : .english
    }

    func save(in defaults: UserDefaults = .standard) {
        defaults.set(rawValue, forKey: "interfaceLanguage")
    }
}

func localized(_ english: String, _ turkish: String) -> String {
    AppLanguage.current() == .turkish ? turkish : english
}
