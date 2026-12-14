// Shared pieces on Ant Design: labelled fields, notices, the form that runs
// an async submit, the pager and the frame of the sign-in pages.
import { Alert, Button, Card, Flex, Form, Input, Pagination, Typography } from 'antd';
import { useId, useState, type ReactNode } from 'react';
import { errorText, useI18n } from './i18n';

export function Field(props: {
    label: string;
    value: string;
    onChange: (v: string) => void;
    type?: string;
    autoComplete?: string;
    inputMode?: 'numeric' | 'email' | 'text';
    prefix?: ReactNode;
}) {
    const id = useId();
    const input = {
        id,
        value: props.value,
        autoComplete: props.autoComplete,
        inputMode: props.inputMode,
        prefix: props.prefix,
        size: 'large' as const,
        onChange: (e: React.ChangeEvent<HTMLInputElement>) => props.onChange(e.target.value),
    };
    return (
        <Form.Item label={props.label} htmlFor={id}>
            {props.type === 'password' ? <Input.Password {...input} /> : <Input type={props.type ?? 'text'} {...input} />}
        </Form.Item>
    );
}

/** A message; only an error is announced as an alert. */
export function Notice({ kind = 'info', children }: { kind?: 'info' | 'error' | 'success'; children: ReactNode }) {
    return <Alert type={kind} showIcon title={children} role={kind === 'error' ? 'alert' : 'status'} style={{ marginBottom: 12 }} />;
}

/**
 * A form that runs an async submit, shows its button busy meanwhile and the
 * error it throws in the user's language.
 */
export function AsyncForm(props: { submit: () => Promise<void>; label: string; children: ReactNode; extra?: ReactNode; block?: boolean }) {
    const { t } = useI18n();
    const [busy, setBusy] = useState(false);
    const [error, setError] = useState<unknown>(null);
    async function onFinish() {
        setBusy(true);
        setError(null);
        try {
            await props.submit();
        } catch (err) {
            setError(err);
        } finally {
            setBusy(false);
        }
    }
    return (
        <Form layout="vertical" requiredMark={false} onFinish={onFinish} className="async-form">
            {props.children}
            {error !== null && <Notice kind="error">{errorText(t, error)}</Notice>}
            <Flex gap={12} align="center" wrap>
                <Button type="primary" htmlType="submit" loading={busy} size={props.block ? 'large' : 'middle'} block={props.block}>
                    {props.label}
                </Button>
                {props.extra}
            </Flex>
        </Form>
    );
}

export function Pager({ page, size, total, onPage }: { page: number; size: number; total: number; onPage: (p: number) => void }) {
    return (
        <Flex justify="flex-end" style={{ marginTop: 16 }}>
            <Pagination current={page} pageSize={size} total={total} onChange={onPage} showSizeChanger={false} hideOnSinglePage />
        </Flex>
    );
}

/** The card of a sign-in page: brand, title and the form. */
export function AuthCard({ title, children, footer }: { title: string; children: ReactNode; footer?: ReactNode }) {
    const { t } = useI18n();
    return (
        <Card className="auth-card">
            <Flex vertical align="center" gap={8} style={{ marginBottom: 20 }}>
                <div className="brand-mark">S</div>
                <Typography.Title level={3} style={{ margin: 0 }}>
                    {title}
                </Typography.Title>
                <Typography.Text type="secondary">{t('app.tagline')}</Typography.Text>
            </Flex>
            {children}
            {footer && <div className="auth-footer">{footer}</div>}
        </Card>
    );
}
