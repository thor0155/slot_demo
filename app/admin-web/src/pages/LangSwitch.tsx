import { TranslationOutlined } from '@ant-design/icons';
import { Button } from 'antd';
import { useI18n } from '../i18n';

/** Switches between English and Traditional Chinese; the choice is remembered. */
export default function LangSwitch() {
    const { t, lang, setLang } = useI18n();
    return (
        <Button type="text" icon={<TranslationOutlined />} aria-label={t('lang.switchLabel')} onClick={() => setLang(lang === 'en' ? 'zh-TW' : 'en')} data-testid="lang-switch">
            {t('lang.switch')}
        </Button>
    );
}
