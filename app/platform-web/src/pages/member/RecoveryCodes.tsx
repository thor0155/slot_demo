import { CopyOutlined, DownloadOutlined, KeyOutlined, PrinterOutlined } from '@ant-design/icons';
import { Button, Flex, Form, Typography } from 'antd';
import { useState } from 'react';
import { createPortal } from 'react-dom';
import { Field, Notice } from '../../components';
import { useI18n } from '../../i18n';

/** The text of the downloaded file: what the codes are for, then one per line. */
export function codesFile(email: string, codes: string[]): string {
    return [`Slot Demo recovery codes for ${email}`, 'Each code works once.', '', ...codes, ''].join('\n');
}

/**
 * A code as auth compares it: case, dashes and spaces ignored, O read as 0
 * and I/L as 1 (auth's recovery.Normalize).
 */
export function normalizeCode(code: string): string {
    return code
        .toLowerCase()
        .replace(/[-\s]/g, '')
        .replace(/o/g, '0')
        .replace(/[il]/g, '1');
}

/**
 * A new set of recovery codes, shown once: the player copies, downloads or
 * prints them, then proves they are saved by typing one of them back from
 * the saved copy, with the list hidden.
 */
export default function RecoveryCodes({ email, codes, onDone }: { email: string; codes: string[]; onDone: () => void }) {
    const { t } = useI18n();
    // whether the last copy worked: the clipboard is missing outside a
    // secure context and refused without permission or focus
    const [copied, setCopied] = useState<boolean | null>(null);
    // the code asked for, by its number in the list (from 1); null while the list is shown
    const [asked, setAsked] = useState<number | null>(null);
    const [typed, setTyped] = useState('');
    const [wrong, setWrong] = useState(false);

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

    function ask() {
        setAsked(1 + Math.floor(Math.random() * codes.length));
        setTyped('');
        setWrong(false);
    }

    function check() {
        if (asked !== null && normalizeCode(typed) === normalizeCode(codes[asked - 1])) onDone();
        else setWrong(true);
    }

    if (asked !== null) {
        return (
            <Form layout="vertical" onFinish={check} style={{ marginBottom: 16 }} data-testid="recovery-confirm">
                <Typography.Paragraph strong>{t('security.confirmTitle')}</Typography.Paragraph>
                <Typography.Paragraph type="secondary">{t('security.confirmHint', { n: asked })}</Typography.Paragraph>
                <Field
                    label={t('security.confirmCode', { n: asked })}
                    value={typed}
                    onChange={(v) => {
                        setTyped(v);
                        setWrong(false);
                    }}
                    autoComplete="off"
                    prefix={<KeyOutlined aria-hidden />}
                />
                {wrong && <Notice kind="error">{t('security.confirmWrong', { n: asked })}</Notice>}
                <Flex gap={8} wrap style={{ marginTop: 12 }}>
                    <Button type="primary" htmlType="submit" disabled={!typed.trim()}>
                        {t('security.confirm')}
                    </Button>
                    <Button onClick={() => setAsked(null)}>{t('security.showAgain')}</Button>
                </Flex>
            </Form>
        );
    }

    return (
        <Flex vertical gap={12} style={{ marginBottom: 16 }} data-testid="recovery-codes">
            <Typography.Text strong>{t('security.codesTitle')}</Typography.Text>
            <Typography.Text type="secondary">{t('security.codesHint')}</Typography.Text>
            <CodeList codes={codes} />
            <Flex gap={8} wrap>
                <Button icon={<CopyOutlined aria-hidden />} onClick={copy}>
                    {t('security.copy')}
                </Button>
                <Button icon={<DownloadOutlined aria-hidden />} onClick={download}>
                    {t('security.download')}
                </Button>
                <Button icon={<PrinterOutlined aria-hidden />} onClick={() => window.print()}>
                    {t('security.print')}
                </Button>
                <Button type="primary" onClick={ask}>
                    {t('security.saved')}
                </Button>
            </Flex>
            {copied === true && <Notice kind="success">{t('security.copied')}</Notice>}
            {copied === false && <Notice kind="error">{t('security.copyFailed')}</Notice>}
            {/* the paper: outside the app, which print hides, so the sheet starts at the top of page one */}
            {createPortal(
                <div className="print-sheet" data-testid="print-sheet">
                    <h1>{t('security.printTitle', { email })}</h1>
                    <p>{t('security.printHint')}</p>
                    <CodeList codes={codes} />
                </div>,
                document.body,
            )}
        </Flex>
    );
}

function CodeList({ codes }: { codes: string[] }) {
    return (
        <ol className="codes">
            {codes.map((c) => (
                <li key={c}>
                    <code>{c}</code>
                </li>
            ))}
        </ol>
    );
}
