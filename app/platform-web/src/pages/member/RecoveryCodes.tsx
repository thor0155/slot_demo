import { CopyOutlined, DownloadOutlined } from '@ant-design/icons';
import { Button, Flex, Typography } from 'antd';
import { useState } from 'react';
import { Notice } from '../../components';
import { useI18n } from '../../i18n';

/** The text of the downloaded file: what the codes are for, then one per line. */
export function codesFile(email: string, codes: string[]): string {
    return [`Slot Demo recovery codes for ${email}`, 'Each code works once.', '', ...codes, ''].join('\n');
}

/**
 * A new set of recovery codes, shown once: the player copies or downloads
 * them and says when they are saved.
 */
export default function RecoveryCodes({ email, codes, onDone }: { email: string; codes: string[]; onDone: () => void }) {
    const { t } = useI18n();
    // whether the last copy worked: the clipboard is missing outside a
    // secure context and refused without permission or focus
    const [copied, setCopied] = useState<boolean | null>(null);

    async function copy() {
        try {
            await navigator.clipboard.writeText(codes.join('\n'));
            setCopied(true);
        } catch {
            setCopied(false);
        }
    }

    function download() {
        const url = URL.createObjectURL(new Blob([codesFile(email, codes)], { type: 'text/plain' }));
        const a = document.createElement('a');
        a.href = url;
        a.download = 'slot-demo-recovery-codes.txt';
        a.click();
        URL.revokeObjectURL(url);
    }

    return (
        <Flex vertical gap={12} style={{ marginBottom: 16 }} data-testid="recovery-codes">
            <Typography.Text strong>{t('security.codesTitle')}</Typography.Text>
            <Typography.Text type="secondary">{t('security.codesHint')}</Typography.Text>
            <ol className="codes">
                {codes.map((c) => (
                    <li key={c}>
                        <code>{c}</code>
                    </li>
                ))}
            </ol>
            <Flex gap={8} wrap>
                <Button icon={<CopyOutlined aria-hidden />} onClick={copy}>
                    {t('security.copy')}
                </Button>
                <Button icon={<DownloadOutlined aria-hidden />} onClick={download}>
                    {t('security.download')}
                </Button>
                <Button type="primary" onClick={onDone}>
                    {t('security.saved')}
                </Button>
            </Flex>
            {copied === true && <Notice kind="success">{t('security.copied')}</Notice>}
            {copied === false && <Notice kind="error">{t('security.copyFailed')}</Notice>}
        </Flex>
    );
}
