import CryptoKit
import Foundation
import UserNotifications

@objc(NotificationService)
final class NotificationService: UNNotificationServiceExtension {
    private let lock = NSLock()
    private var pending: ((UNNotificationContent) -> Void)?
    private var fallback: UNNotificationContent?

    override func didReceive(_ request: UNNotificationRequest,
                             withContentHandler handler: @escaping (UNNotificationContent) -> Void) {
        guard let content = request.content.mutableCopy() as? UNMutableNotificationContent,
              let encoded = content.userInfo["preview"] as? String else {
            handler(request.content)
            return
        }
        content.title = "Paddock"
        content.body = Locale.preferredLanguages.first?.hasPrefix("zh") == true
            ? "有 Agent 需要你处理" : "An agent needs you"
        lock.lock()
        pending = handler
        fallback = content
        lock.unlock()

        guard let preview = try? decrypt(encoded), !preview.title.isEmpty, !preview.body.isEmpty,
              let detailed = content.mutableCopy() as? UNMutableNotificationContent else {
            finish()
            return
        }
        detailed.title = preview.title
        detailed.body = preview.body
        finish(detailed)
    }

    override func serviceExtensionTimeWillExpire() {
        finish()
    }

    private func finish(_ detailed: UNNotificationContent? = nil) {
        lock.lock()
        let handler = pending
        let content = detailed ?? fallback
        pending = nil
        fallback = nil
        lock.unlock()
        if let handler, let content { handler(content) }
    }

    private struct Preview: Decodable {
        let title: String
        let body: String
    }

    private func decrypt(_ encoded: String) throws -> Preview? {
        guard let bytes = Data(base64Encoded: encoded), bytes.count >= 36,
              let directory = FileManager.default.containerURL(
                forSecurityApplicationGroupIdentifier: "group.ing.paddock.app.push") else { return nil }
        let hub = bytes.prefix(8)
        let id = hub.map { String(format: "%02x", $0) }.joined()
        let key = try Data(contentsOf: directory.appendingPathComponent("push-" + id))
        guard key.count == 32 else { return nil }
        let box = try AES.GCM.SealedBox(combined: bytes.dropFirst(8))
        let clear = try AES.GCM.open(box, using: SymmetricKey(data: key),
                                     authenticating: Data("paddock-push-v1".utf8) + hub)
        return try JSONDecoder().decode(Preview.self, from: clear)
    }
}
