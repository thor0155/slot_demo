import { Color } from 'cc';

/** Design resolution: landscape, letterboxed on other aspect ratios. */
export const DESIGN_W = 1280;
export const DESIGN_H = 720;

const hex = (h: string, a = 255) => {
    const c = new Color();
    Color.fromHEX(c, h);
    c.a = a;
    return c;
};

export const Colors = {
    bg: hex('#0c0a1e'),
    panel: hex('#1b1838'),
    panelBorder: hex('#3a3470'),
    input: hex('#120f2a'),
    inputBorder: hex('#4a4390'),
    text: hex('#ece9ff'),
    textDim: hex('#9c96c8'),
    placeholder: hex('#5f5990'),
    primary: hex('#7b5cff'),
    primaryText: hex('#ffffff'),
    secondary: hex('#2c2858'),
    gold: hex('#ffd46b'),
    danger: hex('#ff6b81'),
    success: hex('#4fd1a5'),
    warn: hex('#ffb84d'),
    link: hex('#a99bff'),
    overlay: hex('#000000', 160),
    toast: hex('#26224a', 240),
};

export const FontSize = {
    title: 34,
    heading: 26,
    body: 20,
    small: 16,
};
