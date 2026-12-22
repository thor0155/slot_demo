import { useMutation } from '@tanstack/react-query';
import { Alert, App, Button, Card, Form, Input } from 'antd';
import { useServices } from '../context';
import { errorText } from '../format';
import { useI18n } from '../i18n';

interface Values {
    current: string;
    next: string;
    confirm: string;
}

/** The admin's own password; changing it signs out every other session. */
export default function Account() {
    const { api, session } = useServices();
    const { t } = useI18n();
    const { message } = App.useApp();
    const [form] = Form.useForm<Values>();
    const change = useMutation({
        mutationFn: (v: Values) => api.changePassword(v.current, v.next),
        onSuccess: (s) => {
            session.started(s);
            form.resetFields();
            message.success(t('account.changed'));
        },
    });
    return (
        <Card title={t('account.title')} style={{ maxWidth: 520 }}>
            {change.error && <Alert type="error" showIcon title={errorText(t, change.error)} style={{ marginBottom: 16 }} />}
            <Form form={form} layout="vertical" onFinish={(v) => change.mutate(v)} requiredMark={false}>
                <Form.Item name="current" label={t('account.current')} rules={[{ required: true }]}>
                    <Input.Password autoComplete="current-password" />
                </Form.Item>
                <Form.Item name="next" label={t('account.next')} extra={t('account.nextHint')} rules={[{ required: true, min: 8, max: 128 }]}>
                    <Input.Password autoComplete="new-password" />
                </Form.Item>
                <Form.Item
                    name="confirm"
                    label={t('account.confirm')}
                    dependencies={['next']}
                    rules={[
                        { required: true },
                        ({ getFieldValue }) => ({
                            validator: (_, v) => (!v || v === getFieldValue('next') ? Promise.resolve() : Promise.reject(new Error(t('account.differ')))),
                        }),
                    ]}
                >
                    <Input.Password autoComplete="new-password" />
                </Form.Item>
                <Button type="primary" htmlType="submit" loading={change.isPending}>
                    {t('account.title')}
                </Button>
            </Form>
        </Card>
    );
}
