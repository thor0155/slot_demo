// UI built in code (docs/05-game-client.md): shapes are drawn with Graphics,
// so the client needs no art assets.
import {
    Button, Color, EditBox, Graphics, HorizontalTextAlignment, Label, Layers, Node, UITransform, Vec3,
    VerticalTextAlignment,
} from 'cc';

import { Colors, FontSize } from './theme';

export function makeNode(name: string, parent: Node | null, w = 0, h = 0): Node {
    const n = new Node(name);
    n.layer = Layers.Enum.UI_2D;
    n.addComponent(UITransform).setContentSize(w, h);
    if (parent) parent.addChild(n);
    return n;
}

export function setPos(n: Node, x: number, y: number): Node {
    n.setPosition(new Vec3(x, y, 0));
    return n;
}

export function sizeOf(n: Node): { w: number; h: number } {
    const s = n.getComponent(UITransform)!.contentSize;
    return { w: s.width, h: s.height };
}

/** Fills (and optionally strokes) a rounded rectangle covering the node. */
export function drawBox(n: Node, fill: Color, radius = 12, stroke?: Color, lineWidth = 2): Graphics {
    const g = n.getComponent(Graphics) ?? n.addComponent(Graphics);
    const { w, h } = sizeOf(n);
    g.clear();
    g.fillColor = fill;
    g.roundRect(-w / 2, -h / 2, w, h, radius);
    g.fill();
    if (stroke) {
        g.lineWidth = lineWidth;
        g.strokeColor = stroke;
        g.roundRect(-w / 2, -h / 2, w, h, radius);
        g.stroke();
    }
    return g;
}

export function panel(parent: Node, w: number, h: number, fill = Colors.panel, radius = 18): Node {
    const n = makeNode('Panel', parent, w, h);
    drawBox(n, fill, radius, Colors.panelBorder);
    return n;
}

export interface LabelOptions {
    size?: number;
    color?: Color;
    bold?: boolean;
    width?: number;
    align?: 'left' | 'center' | 'right';
    wrap?: boolean;
}

export function label(parent: Node, text: string, opts: LabelOptions = {}): Label {
    const size = opts.size ?? FontSize.body;
    const n = makeNode('Label', parent, opts.width ?? 0, size + 8);
    const l = n.addComponent(Label);
    l.string = text;
    l.fontSize = size;
    l.lineHeight = size + 6;
    l.color = opts.color ?? Colors.text;
    l.isBold = !!opts.bold;
    l.horizontalAlign = opts.align === 'left' ? HorizontalTextAlignment.LEFT
        : opts.align === 'right' ? HorizontalTextAlignment.RIGHT : HorizontalTextAlignment.CENTER;
    l.verticalAlign = VerticalTextAlignment.CENTER;
    if (opts.width && opts.wrap) {
        l.overflow = Label.Overflow.RESIZE_HEIGHT;
        l.enableWrapText = true;
    } else if (opts.width && opts.bold) {
        l.overflow = Label.Overflow.SHRINK; // keeps button text inside its button
        l.enableWrapText = false;
    }
    // A label rendered to its own texture (the default mode) shows a faint box
    // over its whole area. Regular text uses the shared glyph atlas instead,
    // which has no box but cannot render bold; bold text (titles, buttons)
    // keeps the default mode and sits on coloured shapes, where the box is
    // not visible. Set last: changing the cache mode lays the text out at
    // once, and with the default overflow that resizes the node to the text,
    // which would then be the wrap width.
    if (!opts.bold) {
        l.cacheMode = Label.CacheMode.CHAR;
        if (opts.width) n.getComponent(UITransform)!.width = opts.width;
    }
    if (opts.align === 'left') n.getComponent(UITransform)!.setAnchorPoint(0, 0.5);
    if (opts.align === 'right') n.getComponent(UITransform)!.setAnchorPoint(1, 0.5);
    return l;
}

export type ButtonStyle = 'primary' | 'secondary' | 'link' | 'danger';

export interface UIButton {
    node: Node;
    label: Label;
    setEnabled(on: boolean): void;
    setText(text: string): void;
}

export function button(parent: Node, text: string, w: number, h: number, onClick: () => void,
    style: ButtonStyle = 'primary', fontSize = FontSize.body): UIButton {
    const n = makeNode(`Button:${text}`, parent, w, h);
    const fill = style === 'primary' ? Colors.primary : style === 'danger' ? Colors.danger : Colors.secondary;
    const draw = (enabled: boolean) => {
        if (style === 'link') return;
        const c = fill.clone();
        if (!enabled) c.a = 90;
        drawBox(n, c, h / 2.6);
    };
    draw(true);
    const b = n.addComponent(Button);
    b.transition = Button.Transition.SCALE;
    b.zoomScale = 0.95;
    b.duration = 0.08;
    const l = label(n, text, {
        size: fontSize, width: w - 16, bold: style !== 'link',
        color: style === 'link' ? Colors.link : Colors.primaryText,
    });
    n.on(Button.EventType.CLICK, () => {
        if (b.interactable) onClick();
    });
    return {
        node: n,
        label: l,
        setEnabled(on: boolean) {
            b.interactable = on;
            draw(on);
            l.color = on ? (style === 'link' ? Colors.link : Colors.primaryText) : Colors.textDim;
        },
        setText(s: string) {
            l.string = s;
        },
    };
}

export interface InputOptions {
    password?: boolean;
    maxLength?: number;
    numeric?: boolean;
    email?: boolean;
    onSubmit?: () => void;
}

/** A single-line text field. The EditBox sits on a child node because the
 * background node already has a renderer (Graphics). */
export function input(parent: Node, placeholder: string, w: number, opts: InputOptions = {}): EditBox {
    const h = 52;
    const box = makeNode('Input', parent, w, h);
    drawBox(box, Colors.input, 10, Colors.inputBorder);
    const field = makeNode('EditBox', box, w - 24, h);
    // EditBox adopts children with these names instead of creating its own,
    // so the labels are styled before the component first lays them out.
    for (const [name, color] of [['TEXT_LABEL', Colors.text], ['PLACEHOLDER_LABEL', Colors.placeholder]] as const) {
        const ln = makeNode(name, field, w - 24, h);
        ln.getComponent(UITransform)!.setAnchorPoint(0, 1); // EditBox lays labels out from the top-left
        const l = ln.addComponent(Label);
        l.fontSize = FontSize.body;
        l.lineHeight = FontSize.body + 8;
        l.color = color;
        l.overflow = Label.Overflow.CLAMP;
        l.cacheMode = Label.CacheMode.CHAR;
        l.verticalAlign = VerticalTextAlignment.CENTER;
        l.horizontalAlign = HorizontalTextAlignment.LEFT;
    }
    const eb = field.addComponent(EditBox);
    eb.placeholder = placeholder;
    eb.maxLength = opts.maxLength ?? 254;
    eb.inputMode = opts.numeric ? EditBox.InputMode.NUMERIC
        : opts.email ? EditBox.InputMode.EMAIL_ADDR : EditBox.InputMode.SINGLE_LINE;
    eb.inputFlag = opts.password ? EditBox.InputFlag.PASSWORD : EditBox.InputFlag.DEFAULT;
    eb.returnType = EditBox.KeyboardReturnType.DONE;
    if (opts.onSubmit) {
        const submit = opts.onSubmit;
        field.on(EditBox.EventType.EDITING_RETURN, () => submit());
    }
    return eb;
}

/** Positions children top to bottom, centred on x, starting at top. Returns the y below the last one. */
export function stack(nodes: Node[], top: number, gap: number, x = 0): number {
    let y = top;
    for (const n of nodes) {
        const { h } = sizeOf(n);
        setPos(n, x, y - h / 2);
        y -= h + gap;
    }
    return y + gap;
}

/** A transparent node that swallows touches, under dialogs and toasts. */
export function blocker(parent: Node, w: number, h: number, color = Colors.overlay): Node {
    const n = makeNode('Blocker', parent, w, h);
    drawBox(n, color, 0);
    n.on(Node.EventType.TOUCH_START, (e: { propagationStopped: boolean }) => { e.propagationStopped = true; });
    n.on(Node.EventType.TOUCH_END, (e: { propagationStopped: boolean }) => { e.propagationStopped = true; });
    return n;
}

