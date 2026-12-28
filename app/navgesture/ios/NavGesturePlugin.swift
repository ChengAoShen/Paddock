import ObjectiveC
import UIKit

/// iOS 26 gives every navigation stack a back gesture that starts anywhere on
/// the page (interactiveContentPopGestureRecognizer). In Paddock it took
/// selecting text or a sideways scroll for going back. This leaves only the
/// swipe from the left edge, as before iOS 26.
final class NavGesturePlugin: MyGoPlugin {
    private static var swapped = false

    init() {
        NavGesturePlugin.swap()
        StackGuard.install() // StackGuard.swift
    }

    private static func swap() {
        guard !swapped else { return }
        swapped = true
        let cls: AnyClass = UINavigationController.self
        let origSel = #selector(UIViewController.viewDidLoad)
        let newSel = #selector(UINavigationController.paddock_viewDidLoad)
        guard let original = class_getInstanceMethod(cls, origSel),
              let replaced = class_getInstanceMethod(cls, newSel)
        else { return }
        // UINavigationController may not override viewDidLoad: exchanging
        // then would swap UIViewController's own, for every controller.
        // Give the class its own viewDidLoad first.
        if class_addMethod(cls, origSel, method_getImplementation(replaced), method_getTypeEncoding(replaced)) {
            class_replaceMethod(cls, newSel, method_getImplementation(original), method_getTypeEncoding(original))
        } else {
            method_exchangeImplementations(original, replaced)
        }
        if #available(iOS 26.0, *),
           let get = class_getInstanceMethod(cls, #selector(getter: UINavigationController.interactiveContentPopGestureRecognizer)),
           let ours = class_getInstanceMethod(cls, #selector(UINavigationController.paddock_contentPopGetter)) {
            method_exchangeImplementations(get, ours) // the class's own property
        }
    }

    func call(_ method: String, _ args: [String: Any], _ reply: @escaping PluginReply) {
        switch method {
        case "apply":
            // Stacks made before this plugin swapped viewDidLoad.
            for scene in UIApplication.shared.connectedScenes {
                guard let ws = scene as? UIWindowScene else { continue }
                for w in ws.windows { NavGesturePlugin.walk(w.rootViewController) }
            }
            reply(.success(nil))
        default:
            reply(.failure(PluginFailure("NoMethod", method)))
        }
    }

    static func walk(_ vc: UIViewController?) {
        guard let vc else { return }
        if let nav = vc as? UINavigationController { nav.paddock_edgeOnly() }
        for c in vc.children { walk(c) }
        walk(vc.presentedViewController)
    }
}

extension UINavigationController {
    @objc func paddock_viewDidLoad() {
        paddock_viewDidLoad() // the original, swapped
        paddock_edgeOnly()
    }

    func paddock_edgeOnly() {
        if #available(iOS 26.0, *) {
            interactiveContentPopGestureRecognizer?.isEnabled = false
        }
    }

    /// In place of interactiveContentPopGestureRecognizer's getter: mygo
    /// turns the gesture on again at every page (Navigation.updatePopGestures,
    /// since its 1.0), which undid paddock_edgeOnly. For its stacks there is
    /// none to turn on; any other stack's is as it is.
    @available(iOS 26.0, *)
    @objc dynamic func paddock_contentPopGetter() -> UIGestureRecognizer? {
        let g = paddock_contentPopGetter() // the original, swapped
        guard let d = delegate, NSStringFromClass(type(of: d)) == "MyGoHost.Navigation" else { return g }
        g?.isEnabled = false
        return nil
    }
}
