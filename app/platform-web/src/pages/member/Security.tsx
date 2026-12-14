import { LockOutlined, SafetyCertificateOutlined } from '@ant-design/icons';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { Button, Card, Col, Flex, Row, Skeleton, Typography } from 'antd';
import { QRCodeSVG } from 'qrcode.react';
import { useState } from 'react';
import type { TotpSetup } from '../../api/auth';
import { AsyncForm, Field, Notice } from '../../components';
import { useApp } from '../../context';
import { errorText, useI18n } from '../../i18n';

/** The key in groups of four, for typing into an authenticator app. */
export function groupKey(secret: string): string {
    return secret.replace(/(.{4})/g, '$1 ').trim();
}

export default function Security() {
    const { t } = useI18n();
    const { api } = useApp();
    const queries = useQueryClient();
    const me = useQuery({ queryKey: ['me'], queryFn: () => api.auth.me() });

    const [oldPassword, setOld] = useState('');
    const [newPassword, setNew] = useState('');
    const [changed, setChanged] = useState(false);
    const [setup, setSetup] = useState<TotpSetup | null>(null);
    const [code, setCode] = useState('');
    const [setupError, setSetupError] = useState<unknown>(null);
    const [starting, setStarting] = useState(false);

    if (me.isError) return <Notice kind="error">{errorText(t, me.error)}</Notice>;
    if (!me.data) return <Skeleton active />;
    const enabled = me.data.totp_enabled;

    async function changePassword() {
        // every other session is signed out; this one continues with the new pair
        api.session.set(await api.auth.changePassword(oldPassword, newPassword));
        setOld('');
        setNew('');
        setChanged(true);
    }

    async function startSetup() {
        setSetupError(null);
        setStarting(true);
        try {
            setSetup(await api.auth.totpSetup());
        } catch (err) {
            setSetupError(err);
        } finally {
            setStarting(false);
        }
    }

    async function toggle() {
        const user = enabled ? await api.auth.totpDisable(code.trim()) : await api.auth.totpEnable(code.trim());
        api.session.setUser(user);
        queries.setQueryData(['me'], user);
        setSetup(null);
        setCode('');
    }

    return (
        <Row gutter={[24, 24]}>
            <Col xs={24} lg={12}>
                <Card
                    type="inner"
                    title={
                        <Flex gap={8}>
                            <LockOutlined aria-hidden />
                            {t('security.password')}
                        </Flex>
                    }
                >
                    <AsyncForm submit={changePassword} label={t('form.save')}>
                        <Typography.Paragraph type="secondary">{t('security.passwordHint')}</Typography.Paragraph>
                        <Field label={t('form.oldPassword')} value={oldPassword} onChange={setOld} type="password" autoComplete="current-password" />
                        <Field label={t('form.newPassword')} value={newPassword} onChange={setNew} type="password" autoComplete="new-password" />
                        {changed && <Notice kind="success">{t('security.passwordDone')}</Notice>}
                    </AsyncForm>
                </Card>
            </Col>
            <Col xs={24} lg={12}>
                <Card
                    type="inner"
                    title={
                        <Flex gap={8}>
                            <SafetyCertificateOutlined aria-hidden />
                            {t('security.totp')}
                        </Flex>
                    }
                >
                    <Notice kind={enabled ? 'success' : 'info'}>{enabled ? t('security.totpOn') : t('security.totpOff')}</Notice>
                    {enabled || setup ? (
                        <AsyncForm submit={toggle} label={enabled ? t('security.disable') : t('security.enable')}>
                            {setup && !enabled && (
                                <Flex vertical gap={12} style={{ marginBottom: 16 }}>
                                    <Typography.Text type="secondary">{t('security.scan')}</Typography.Text>
                                    <div className="qr">
                                        <QRCodeSVG value={setup.otpauth_uri} size={160} />
                                    </div>
                                    <code className="key" data-testid="totp-key">
                                        {groupKey(setup.secret)}
                                    </code>
                                </Flex>
                            )}
                            {enabled && <Typography.Paragraph type="secondary">{t('security.disableHint')}</Typography.Paragraph>}
                            <Field label={t('form.code')} value={code} onChange={setCode} inputMode="numeric" autoComplete="one-time-code" />
                        </AsyncForm>
                    ) : (
                        <Button type="primary" onClick={startSetup} loading={starting}>
                            {t('security.setup')}
                        </Button>
                    )}
                    {setupError !== null && <Notice kind="error">{errorText(t, setupError)}</Notice>}
                </Card>
            </Col>
        </Row>
    );
}
