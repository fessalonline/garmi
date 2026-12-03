import SwiftUI
import WebKit
import Garmi

@main
struct MobileApp: App {
    var body: some Scene {
        WindowGroup { GarmiWebView().ignoresSafeArea() }
    }
}

/// Starts the in-process Go server (gomobile-bound package `mobile`) and
/// shows its pages in a WKWebView.
struct GarmiWebView: UIViewRepresentable {
    func makeUIView(context: Context) -> WKWebView {
        let web = WKWebView(frame: .zero, configuration: WKWebViewConfiguration())
        var error: NSError?
        let url = MobileStart(GarmiHost(), &error)
        if let error {
            web.loadHTMLString("<p>Could not start the app: \(error.localizedDescription)</p>", baseURL: nil)
        } else if let u = URL(string: url) {
            web.load(URLRequest(url: u))
        }
        return web
    }

    func updateUIView(_ web: WKWebView, context: Context) {}
}
