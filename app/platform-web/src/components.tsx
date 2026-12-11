// Small shared pieces: forms, notices, the pager.
import { useState, type FormEvent, type ReactNode } from 'react';
import { errorText, useI18n } from './i18n';

export function Field(props: {
    label: string;
    value: string;
    onChange: (v: string) => void;
    type?: string;
    autoComplete?: string;
    inputMode?: 'numeric' | 'email' | 'text';
}) {
    return (
        <label className="field">
            <span>{props.label}</span>
            <input
                type={props.type ?? 'text'}
                value={props.value}
                autoComplete={props.autoComplete}
                inputMode={props.inputMode}
                onChange={(e) => props.onChange(e.target.value)}
            />
        </label>
    );
}

export function Notice({ kind = 'info', children }: { kind?: 'info' | 'error' | 'success'; children: ReactNode }) {
    return (
        <p className={`notice ${kind}`} role={kind === 'error' ? 'alert' : 'status'}>
            {children}
        </p>
    );
}

/**
 * A form that runs an async submit, disables itself meanwhile and shows the
 * error it throws in the user's language.
 */
export function AsyncForm(props: { submit: () => Promise<void>; label: string; children: ReactNode; extra?: ReactNode }) {
    const { t } = useI18n();
    const [busy, setBusy] = useState(false);
    const [error, setError] = useState<unknown>(null);
    async function onSubmit(e: FormEvent) {
        e.preventDefault();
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
        <form className="form" onSubmit={onSubmit}>
            {props.children}
            {error !== null && <Notice kind="error">{errorText(t, error)}</Notice>}
            <div className="actions">
                <button type="submit" disabled={busy}>
                    {busy ? t('form.busy') : props.label}
                </button>
                {props.extra}
            </div>
        </form>
    );
}

export function Pager({ page, size, total, onPage }: { page: number; size: number; total: number; onPage: (p: number) => void }) {
    const { t } = useI18n();
    const pages = Math.max(1, Math.ceil(total / size));
    return (
        <div className="pager">
            <button type="button" disabled={page <= 1} onClick={() => onPage(page - 1)}>
                {t('page.prev')}
            </button>
            <span>{t('page.of', { page, pages })}</span>
            <button type="button" disabled={page >= pages} onClick={() => onPage(page + 1)}>
                {t('page.next')}
            </button>
        </div>
    );
}
