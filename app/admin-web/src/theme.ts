import type { ThemeConfig } from 'antd';

export const theme: ThemeConfig = {
    token: {
        colorPrimary: '#1677ff',
        borderRadius: 8,
        fontFamily: "Inter, 'Noto Sans TC', system-ui, -apple-system, 'Segoe UI', sans-serif",
    },
    components: {
        Layout: { siderBg: '#0f172a', headerBg: '#ffffff', bodyBg: '#f5f7fb' },
        Menu: { darkItemBg: '#0f172a', darkSubMenuItemBg: '#0f172a', darkItemSelectedBg: '#1677ff' },
        Card: { headerFontSize: 16 },
    },
};
