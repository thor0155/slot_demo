import { Node } from 'cc';

import type { AppContext } from '../../core/context';
import { isEmail } from '../../core/format';
import { t } from '../../core/i18n';
import { View } from '../../core/ViewManager';
import { ApiError } from '../../net/errors';
import { FontSize } from '../../ui/theme';
import { button, input, stack } from '../../ui/widgets';
import { authLayout, FIELD_W, formError, formTop, submit } from './common';

export class LoginView extends View {
    constructor(private readonly ctx: AppContext, private readonly email = '') {
        super();
    }

    build(root: Node): void {
        const H = 440;
        const card = authLayout(this.ctx, root, t('login.title'), H);
        const go = () => void this.login();
        this.emailBox = input(card, t('common.email'), FIELD_W, { email: true, onSubmit: go });
        this.emailBox.string = this.email;
        this.passwordBox = input(card, t('common.password'), FIELD_W, { password: true, maxLength: 128, onSubmit: go });
        this.submitBtn = button(card, t('login.submit'), FIELD_W, 56, go);
        const register = button(card, t('login.register'), 200, 36, () => this.ctx.nav.register(), 'link', FontSize.small);
        const forgot = button(card, t('login.forgot'), 200, 36, () => this.ctx.nav.forgotPassword(this.emailBox.string.trim()),
            'link', FontSize.small);
        const y = stack([this.emailBox.node.parent!, this.passwordBox.node.parent!, this.submitBtn.node], formTop(H), 18);
        register.node.setPosition(-110, y - 40);
        forgot.node.setPosition(110, y - 40);
    }

    private emailBox!: ReturnType<typeof input>;
    private passwordBox!: ReturnType<typeof input>;
    private submitBtn!: ReturnType<typeof button>;

    private async login(): Promise<void> {
        const email = this.emailBox.string.trim();
        const password = this.passwordBox.string;
        if (!email || !password) return formError(this.ctx, 'form.required');
        if (!isEmail(email)) return formError(this.ctx, 'form.badEmail');
        await submit(this.ctx, this.submitBtn, async () => {
            try {
                const r = await this.ctx.auth.login(email, password);
                if (r.mfa_required && r.mfa_token) {
                    this.ctx.nav.mfa(r.mfa_token);
                } else if (r.tokens) {
                    this.ctx.nav.signedIn(r.tokens);
                }
            } catch (err) {
                if (err instanceof ApiError && err.code === 'EmailNotVerified') {
                    // The password was right: send a fresh code and finish the registration.
                    await this.ctx.auth.resend(email).catch(() => undefined);
                    this.ctx.nav.verifyEmail(email, password);
                    return;
                }
                throw err;
            }
        });
    }
}
