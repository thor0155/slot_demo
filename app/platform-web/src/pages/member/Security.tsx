import { LockOutlined, SafetyCertificateOutlined } from '@ant-design/icons';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { Button, Card, Col, Divider, Flex, Row, Skeleton, Typography } from 'antd';
import { QRCodeSVG } from 'qrcode.react';
import { useState } from 'react';
import { useLocation } from 'react-router';
import { withoutCodes, type TotpRecovery, type TotpSetup } from '../../api/auth';
import type { UserInfo } from '../../api/session';
import { AsyncForm, Field, Notice } from '../../components';
import { useApp } from '../../context';
import { dateTime } from '../../format';
import { errorText, useI18n } from '../../i18n';
import RecoveryCodes from './RecoveryCodes';

/** The key in groups of four, for typing into an authenticator app. */
export function groupKey(secret: string): string {
    return secret.replace(/(.{4})/g, '$1 ').trim();
}

/** At or below this many codes left the page asks for a new set. */
export const FEW_CODES = 3;

export default function Security() {
    const { t, lang } = useI18n();
    const { api } = useApp();
    const queries = useQueryClient();
    const me = useQuery({ queryKey: ['me'], queryFn: () => api.auth.me() });
    // a sign-in whose request to turn two-step verification off came due
    const resetDone = (useLocation().state as { totpReset?: boolean } | null)?.totpReset;
    const [resetCancelled, setResetCancelled] = useState(false);

    const [oldPassword, setOld] = useState('');
    const [newPassword, setNew] = useState('');
    const [changed, setChanged] = useState(false);
    const [setup, setSetup] = useState<TotpSetup | null>(null);
    const [code, setCode] = useState('');
    const [setupError, setSetupError] = useState<unknown>(null);
    const [starting, setStarting] = useState(false);
    // turning off with a recovery code instead of an app code
    const [recovery, setRecovery] = useState(false);
    const [newCode, setNewCode] = useState('');
    // a new set of recovery codes, shown until the player has saved them
    const [codes, setCodes] = useState<string[] | null>(null);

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
            setSetup(await api.auth.totpSetup(enabled ? replacing?.token : undefined));
        } catch (err) {
            setSetupError(err);
        } finally {
            setStarting(false);
        }
    }

    function show(user: UserInfo) {
        api.session.setUser(user);
        queries.setQueryData(['me'], user);
    }

    function issued(r: TotpRecovery) {
        show(withoutCodes(r));
        setCodes(r.recovery_codes);
    }

    async function enable() {
        issued(await api.auth.totpEnable(code.trim(), enabled ? replacing?.token : undefined));
        if (enabled) api.session.endReenroll();
        setSetup(null);
        setCode('');
    }

    async function disable() {
        show(await api.auth.totpDisable(recovery ? { recovery_code: code.trim() } : { code: code.trim() }));
        api.session.endReenroll();
        setCode('');
        setRecovery(false);
        setCodes(null);
    }

    async function cancelReset() {
        show(await api.auth.cancelTotpReset());
        setResetCancelled(true);
    }

    async function regenerate() {
        issued(await api.auth.newRecoveryCodes(newCode.trim()));
        setNewCode('');
    }

    const left = me.data.recovery_codes_left ?? 0;
    // after a sign-in with a recovery code: until it ends a new authenticator
    // may replace the lost one (this client only: the token is the session's)
    const replacing = api.session.reenroll;

    function setupButton(label: string) {
        return (
            <Button type="primary" onClick={startSetup} loading={starting} style={{ alignSelf: 'flex-start' }}>
                {label}
            </Button>
        );
    }

    function setupForm(label: string) {
        if (!setup) return null;
        return (
            <AsyncForm
                submit={enable}
                label={label}
                extra={
                    enabled && (
                        <Button type="link" onClick={() => setSetup(null)}>
                            {t('form.cancel')}
                        </Button>
                    )
                }
            >
                <Flex vertical gap={12} style={{ marginBottom: 16 }}>
                    <Typography.Text type="secondary">{t('security.scan')}</Typography.Text>
                    <div className="qr">
                        <QRCodeSVG value={setup.otpauth_uri} size={160} />
                    </div>
                    <code className="key" data-testid="totp-key">
                        {groupKey(setup.secret)}
                    </code>
                </Flex>
                <Field label={t('form.code')} value={code} onChange={setCode} inputMode="numeric" autoComplete="one-time-code" />
            </AsyncForm>
        );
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
                    {!enabled && resetDone && <Notice kind="success">{t('security.resetDone')}</Notice>}
                    {resetCancelled && <Notice kind="success">{t('security.resetCancelled')}</Notice>}
                    {enabled && me.data.totp_reset_due_at && (
                        <AsyncForm submit={cancelReset} label={t('security.resetCancel')}>
                            <Notice kind="error">{t('security.resetPending', { due: dateTime(me.data.totp_reset_due_at, lang) })}</Notice>
                        </AsyncForm>
                    )}
                    {codes && <RecoveryCodes email={me.data.email} codes={codes} onDone={() => setCodes(null)} />}
                    {enabled && !codes && replacing && setup && setupForm(t('security.replace'))}
                    {enabled && !codes && !(replacing && setup) && (
                        <>
                            {replacing && (
                                <Flex vertical gap={12} style={{ marginBottom: 16 }} data-testid="reenroll">
                                    <Notice>{t('security.reenroll', { until: dateTime(replacing.until, lang) })}</Notice>
                                    {setupButton(t('security.reenrollStart'))}
                                </Flex>
                            )}
                            <Typography.Paragraph data-testid="codes-left">{t('security.codesLeft', { count: left })}</Typography.Paragraph>
                            {left <= FEW_CODES && <Notice kind="error">{t('security.codesLow')}</Notice>}
                            <Divider titlePlacement="start" plain>
                                {t('security.newCodes')}
                            </Divider>
                            <AsyncForm submit={regenerate} label={t('security.newCodes')}>
                                <Typography.Paragraph type="secondary">{t('security.newCodesHint')}</Typography.Paragraph>
                                <Field label={t('form.code')} value={newCode} onChange={setNewCode} inputMode="numeric" autoComplete="one-time-code" />
                            </AsyncForm>
                            <Divider titlePlacement="start" plain>
                                {t('security.disable')}
                            </Divider>
                            <AsyncForm
                                key={recovery ? 'recovery' : 'app'}
                                submit={disable}
                                label={t('security.disable')}
                                extra={
                                    <Button
                                        type="link"
                                        onClick={() => {
                                            setRecovery(!recovery);
                                            setCode('');
                                        }}
                                    >
                                        {recovery ? t('login.useApp') : t('login.useRecovery')}
                                    </Button>
                                }
                            >
                                <Typography.Paragraph type="secondary">{recovery ? t('security.disableRecoveryHint') : t('security.disableHint')}</Typography.Paragraph>
                                {recovery ? (
                                    <Field label={t('form.recoveryCode')} value={code} onChange={setCode} autoComplete="off" />
                                ) : (
                                    <Field label={t('form.code')} value={code} onChange={setCode} inputMode="numeric" autoComplete="one-time-code" />
                                )}
                            </AsyncForm>
                        </>
                    )}
                    {!enabled && (setup ? setupForm(t('security.enable')) : setupButton(t('security.setup')))}
                    {setupError !== null && <Notice kind="error">{errorText(t, setupError)}</Notice>}
                </Card>
            </Col>
        </Row>
    );
}
