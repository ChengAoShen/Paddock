import ObjectiveC
import UIKit

/// StackGuard keeps mygo's stack of screens in step with Go's router.
///
/// mygo's Navigation.setStack (pinned github.com/egoist/mygo
/// v0.11.2-0.20261204000232-e577a4d76f94, MyGoHost/Navigation.swift) calls
/// setViewControllers(_:animated:) whenever Go's router changes, also while
/// a push or a pop still animates: opening a conversation and going back (or
/// switching tabs, or tapping again) quickly. UIKit then drops or garbles the
/// change ("nested push/pop"), Go keeps it as sent and never sends it again,
/// and the screen and the page disagree until the app restarts: an empty
/// "Conversation" screen over the Board, or the Board's large title "看板"
/// over a conversation's head.
///
/// Here a change asked for while a transition runs waits for its end (the
/// latest one only), and is applied in Navigation's didShow before mygo
/// reads the stack there: otherwise it took the screen it had not yet
/// pushed for one the user popped, and sent Go back.
///
/// Remove with the mygo version that has docs/upstream/
/// mygo-setstack-during-transition.patch.
enum StackGuard {
    private static var installed = false

    static func install() {
        guard !installed else { return }
        installed = true
        // Both or neither: deferring without flushing in didShow would let
        // mygo report the deferred screens as popped.
        guard let navCls = NSClassFromString("MyGoHost.Navigation") else { return }
        let didShowSel = #selector(UINavigationControllerDelegate.navigationController(_:didShow:animated:))
        let cls: AnyClass = UINavigationController.self
        let setSel = #selector(UINavigationController.setViewControllers(_:animated:))
        let newSel = #selector(UINavigationController.paddock_setViewControllers(_:animated:))
        guard let didShow = class_getInstanceMethod(navCls, didShowSel),
              let original = class_getInstanceMethod(cls, setSel),
              let replaced = class_getInstanceMethod(cls, newSel)
        else { return }

        typealias DidShow = @convention(c) (AnyObject, Selector, UINavigationController, UIViewController, Bool) -> Void
        let old = unsafeBitCast(method_getImplementation(didShow), to: DidShow.self)
        let block: @convention(block) (AnyObject, UINavigationController, UIViewController, Bool) -> Void = { me, nav, vc, animated in
            guard nav.paddock_hasPending else {
                old(me, didShowSel, nav, vc, animated)
                return
            }
            // A change waits: UIKit ignores setViewControllers inside didShow,
            // and mygo, reading the stack now, would take the screens not yet
            // pushed for ones the user popped. Apply it just after, then let
            // mygo read the stack: at once if it showed at once, else in the
            // didShow its animation ends with.
            DispatchQueue.main.async {
                nav.paddock_flushPending()
                if !nav.paddock_hasPending, nav.transitionCoordinator == nil, let top = nav.topViewController {
                    old(me, didShowSel, nav, top, false)
                }
            }
        }
        method_setImplementation(didShow, imp_implementationWithBlock(block))

        if class_addMethod(cls, setSel, method_getImplementation(replaced), method_getTypeEncoding(replaced)) {
            class_replaceMethod(cls, newSel, method_getImplementation(original), method_getTypeEncoding(original))
        } else {
            method_exchangeImplementations(original, replaced)
        }
    }
}

private var pendingKey: UInt8 = 0

private final class PendingStack {
    let vcs: [UIViewController]
    let animated: Bool
    init(_ vcs: [UIViewController], _ animated: Bool) {
        self.vcs = vcs
        self.animated = animated
    }
}

extension UINavigationController {
    /// mygo's stacks alone: system pickers and sheets are left as they are.
    fileprivate var paddock_isMyGo: Bool {
        guard let d = delegate else { return false }
        return NSStringFromClass(type(of: d)) == "MyGoHost.Navigation"
    }

    @objc dynamic func paddock_setViewControllers(_ vcs: [UIViewController], animated: Bool) {
        if paddock_isMyGo, let tc = transitionCoordinator {
            objc_setAssociatedObject(self, &pendingKey, PendingStack(vcs, animated), .OBJC_ASSOCIATION_RETAIN_NONATOMIC)
            paddock_retryAfter(tc)
            return
        }
        paddock_setViewControllers(vcs, animated: animated) // the original, swapped
    }

    /// paddock_retryAfter flushes once tc's transition ends (also where an
    /// interactive pop is cancelled, which has no didShow); a transition
    /// that already ended takes no completion: then on the next turn.
    private func paddock_retryAfter(_ tc: UIViewControllerTransitionCoordinator) {
        let queued = tc.animate(alongsideTransition: nil) { [weak self] _ in
            DispatchQueue.main.async { self?.paddock_flushPending() }
        }
        if !queued {
            DispatchQueue.main.asyncAfter(deadline: .now() + 0.05) { [weak self] in self?.paddock_flushPending() }
        }
    }

    fileprivate var paddock_hasPending: Bool {
        objc_getAssociatedObject(self, &pendingKey) != nil
    }

    /// paddock_flushPending applies a change that waited for a transition;
    /// a transition begun since makes it wait for that one.
    func paddock_flushPending() {
        guard let p = objc_getAssociatedObject(self, &pendingKey) as? PendingStack else { return }
        if let tc = transitionCoordinator {
            paddock_retryAfter(tc)
            return
        }
        objc_setAssociatedObject(self, &pendingKey, nil, .OBJC_ASSOCIATION_RETAIN_NONATOMIC)
        if p.vcs == viewControllers { return }
        // One level in or out animates as asked; a bigger jump shows at once.
        let animated = p.animated && view.window != nil && abs(p.vcs.count - viewControllers.count) <= 1
        paddock_setViewControllers(p.vcs, animated: animated) // the original
    }
}
