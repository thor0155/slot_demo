// Switches full-screen views and shows overlays (toasts, dialogs) above them.
import { Label, Node, Tween, tween, UIOpacity } from 'cc';

import { coverWaitMs, LoadingConfig } from '../config';
import { Colors, DESIGN_H, DESIGN_W, FontSize } from '../ui/theme';
import { blocker, button, ButtonStyle, drawBox, label, makeNode, panel, setPos } from '../ui/widgets';

/** A full-screen screen. build() runs with root already in the scene. */
export abstract class View {
    root!: Node;
    private cleanups: (() => void)[] = [];

    abstract build(root: Node): void;

    /** Registers something to undo when the view is left (listeners, timers). */
    protected onDispose(fn: () => void): void {
        this.cleanups.push(fn);
    }

    dispose(): void {
        for (const fn of this.cleanups.splice(0)) fn();
    }
}

export interface DialogButton {
    text: string;
    style?: ButtonStyle;
    onClick?: () => void;
}

export type ToastKind = 'info' | 'error' | 'success';

export class ViewManager {
    private readonly content: Node;
    private readonly overlay: Node;
    private current: View | null = null;
    private factory: (() => View) | null = null;
    private toastNode: Node | null = null;
    private coverNode: Node | null = null;
    private coverTiming: LoadingConfig | null = null;
    private coverShownAt = 0;
    private lifting = false;

    constructor(canvas: Node) {
        this.content = makeNode('Views', canvas, DESIGN_W, DESIGN_H);
        this.overlay = makeNode('Overlay', canvas, DESIGN_W, DESIGN_H);
    }

    get view(): View | null {
        return this.current;
    }

    show(factory: () => View): void {
        this.closeDialogs();
        if (this.current) {
            this.current.dispose();
            this.current.root.destroy();
        }
        this.factory = factory;
        const view = factory();
        view.root = makeNode(view.constructor.name, this.content, DESIGN_W, DESIGN_H);
        this.current = view;
        view.build(view.root);
    }

    /**
     * A full-screen loading screen over the views (dialogs and toasts still
     * show above it) until uncover(). The view builds under it, so the player
     * never sees a half-ready screen. build() draws the logo on a node that
     * fades in; it should use what fades (Labels), not Graphics.
     */
    cover(build: (logo: Node) => void, timing: LoadingConfig): void {
        this.coverNode?.destroy();
        const layer = makeNode('Cover', this.overlay, DESIGN_W, DESIGN_H);
        layer.setSiblingIndex(0);
        blocker(layer, DESIGN_W, DESIGN_H, Colors.bg, true);
        const logo = makeNode('Logo', layer, DESIGN_W, DESIGN_H);
        build(logo);
        const op = logo.addComponent(UIOpacity);
        op.opacity = 0;
        tween(op).to(timing.fadeInMs / 1000, { opacity: 255 }).start();
        this.coverNode = layer;
        this.coverTiming = timing;
        this.coverShownAt = Date.now();
        this.lifting = false;
    }

    /** Whether the loading screen is up and still covers the view (not yet fading out). */
    get covered(): boolean {
        return !!this.coverNode?.isValid;
    }

    /**
     * Lifts the loading screen: once the logo has been fully in for holdMs,
     * it fades out. Does nothing when there is none or it is already lifting.
     */
    uncover(): void {
        const n = this.coverNode;
        const timing = this.coverTiming;
        if (!n?.isValid || !timing || this.lifting) return;
        this.lifting = true;
        const wait = coverWaitMs(timing, this.coverShownAt, Date.now());
        const op = n.addComponent(UIOpacity);
        tween(op).delay(wait / 1000).call(() => {
            if (this.coverNode === n) this.coverNode = null;
            const b = n.getChildByName('Blocker'); // the view below takes clicks while it fades
            b?.off(Node.EventType.TOUCH_START);
            b?.off(Node.EventType.TOUCH_END);
        }).to(timing.fadeOutMs / 1000, { opacity: 0 }).call(() => {
            n.walk((c) => {
                const o = c.getComponent(UIOpacity);
                if (o) Tween.stopAllByTarget(o);
            });
            if (n.isValid) n.destroy();
        }).start();
    }

    /** Rebuilds the current view, e.g. after a language switch. */
    reload(): void {
        if (this.factory) this.show(this.factory);
    }

    toast(text: string, kind: ToastKind = 'info', seconds = 2.6): void {
        this.toastNode?.destroy();
        const color = kind === 'error' ? Colors.danger : kind === 'success' ? Colors.success : Colors.text;
        const n = makeNode('Toast', this.overlay, 640, 64);
        drawBox(n, Colors.toast, 14, color, 2);
        label(n, text, { size: FontSize.body, color, width: 600 });
        setPos(n, 0, -DESIGN_H / 2 + 90);
        const op = n.addComponent(UIOpacity);
        this.toastNode = n;
        tween(op).delay(seconds).to(0.3, { opacity: 0 }).call(() => {
            if (n.isValid) n.destroy();
            if (this.toastNode === n) this.toastNode = null;
        }).start();
    }

    /** A modal dialog; every button closes it. */
    dialog(title: string, message: string, buttons: DialogButton[]): Node {
        const layer = makeNode('Dialog', this.overlay, DESIGN_W, DESIGN_H);
        blocker(layer, DESIGN_W, DESIGN_H);
        const box = panel(layer, 560, 300);
        const t = label(box, title, { size: FontSize.heading, bold: true, width: 500 });
        setPos(t.node, 0, 100);
        const m = label(box, message, { size: FontSize.body, color: Colors.textDim, width: 500, wrap: true });
        setPos(m.node, 0, 25);
        const bw = Math.min(220, (500 - (buttons.length - 1) * 16) / buttons.length);
        buttons.forEach((b, i) => {
            const x = (i - (buttons.length - 1) / 2) * (bw + 16);
            const btn = button(box, b.text, bw, 56, () => {
                layer.destroy();
                b.onClick?.();
            }, b.style ?? (i === buttons.length - 1 ? 'primary' : 'secondary'));
            setPos(btn.node, x, -90);
        });
        return layer;
    }

    closeDialogs(): void {
        for (const c of [...this.overlay.children]) {
            if (c.name === 'Dialog') c.destroy();
        }
    }

    /** For UI tests: the visible text of every label under the view and overlays. */
    texts(): string[] {
        const out: string[] = [];
        const walk = (n: Node) => {
            const l = n.getComponent(Label);
            if (l && n.activeInHierarchy && l.string) out.push(l.string);
            n.children.forEach(walk);
        };
        walk(this.content);
        walk(this.overlay);
        return out;
    }
}
