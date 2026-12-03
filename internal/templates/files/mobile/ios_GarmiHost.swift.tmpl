import Foundation
import Network
import UIKit
import Garmi

/// Native side of pkg/mobile.Capabilities. Each capability listed in
/// supported() is implemented in call(); anything else throws an error whose
/// description starts with "unavailable".
final class GarmiHost: NSObject, MobileHostProtocol {
    private let monitor = NWPathMonitor()

    override init() {
        super.init()
        monitor.start(queue: DispatchQueue(label: "garmi.network"))
        UIDevice.current.isBatteryMonitoringEnabled = true
    }

    func supported() -> String { "share,haptics,battery,network,safeAreaInsets" }

    func call(_ capability: String?, method: String?, payload: String?) throws -> String {
        let args = (try? JSONSerialization.jsonObject(with: Data((payload ?? "{}").utf8))) as? [String: Any] ?? [:]
        switch "\(capability ?? "").\(method ?? "")" {
        case "share.share":
            let items = [args["text"], args["url"]].compactMap { $0 as? String }.filter { !$0.isEmpty }
            DispatchQueue.main.async {
                let vc = UIActivityViewController(activityItems: items, applicationActivities: nil)
                Self.rootViewController()?.present(vc, animated: true)
            }
            return "{}"
        case "haptics.impact":
            DispatchQueue.main.async {
                switch args["style"] as? String {
                case "success": UINotificationFeedbackGenerator().notificationOccurred(.success)
                case "error": UINotificationFeedbackGenerator().notificationOccurred(.error)
                case "light": UIImpactFeedbackGenerator(style: .light).impactOccurred()
                case "heavy": UIImpactFeedbackGenerator(style: .heavy).impactOccurred()
                default: UIImpactFeedbackGenerator(style: .medium).impactOccurred()
                }
            }
            return "{}"
        case "battery.status":
            let d = UIDevice.current
            return json(["level": Double(d.batteryLevel), "charging": d.batteryState == .charging || d.batteryState == .full])
        case "network.status":
            let p = monitor.currentPath
            let type = p.usesInterfaceType(.wifi) ? "wifi" : p.usesInterfaceType(.cellular) ? "cellular"
                : p.usesInterfaceType(.wiredEthernet) ? "ethernet" : p.status == .satisfied ? "unknown" : "none"
            return json(["connected": p.status == .satisfied, "type": type, "metered": p.isExpensive])
        case "safeAreaInsets.insets":
            let i = DispatchQueue.main.sync { Self.rootViewController()?.view.safeAreaInsets ?? .zero }
            return json(["top": i.top, "right": i.right, "bottom": i.bottom, "left": i.left])
        default:
            throw NSError(domain: "garmi", code: 1, userInfo: [NSLocalizedDescriptionKey:
                "unavailable: \(capability ?? "").\(method ?? "") is not implemented in GarmiHost.swift"])
        }
    }

    private func json(_ v: [String: Any]) -> String {
        String(data: (try? JSONSerialization.data(withJSONObject: v)) ?? Data("{}".utf8), encoding: .utf8) ?? "{}"
    }

    private static func rootViewController() -> UIViewController? {
        (UIApplication.shared.connectedScenes.first as? UIWindowScene)?.keyWindow?.rootViewController
    }
}
