import type { ThemeConfig } from 'antd';

// The player site's look: the admin web's Ant Design base, with a dark
// header and a violet accent for the games.
export const theme: ThemeConfig = {
    token: {
        colorPrimary: '#6d4aff',
        colorLink: '#6d4aff',
        borderRadius: 10,
        fontFamily: "Inter, 'Noto Sans TC', system-ui, -apple-system, 'Segoe UI', sans-serif",
    },
    components: {
        Layout: { headerBg: '#0f172a', bodyBg: '#f5f6fb', footerBg: 'transparent', headerPadding: '0 24px' },
        Menu: { darkItemBg: '#0f172a', darkItemSelectedBg: 'rgba(109, 74, 255, 0.9)', horizontalLineHeight: '64px' },
        Card: { headerFontSize: 16 },
    },
};
