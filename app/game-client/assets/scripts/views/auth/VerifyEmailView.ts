import { Node } from 'cc';

import type { AppContext } from '../../core/context';
import { isOtp } from '../../core/format';
import { t } from '../../core/i18n';
import { View } from '../../core/ViewManager';
import { Colors, FontSize } from '../../ui/theme';
import { button, input, label, setPos, stack } from '../../ui/widgets';
import { authLayout, FIELD_W, formError, formTop, submit } from './common';

/** The server allows one resend per 60 seconds. */
const RESEND_COOLDOWN_S = 60;

export class VerifyEmailView extends View {
    private codeBox!: ReturnType<typeof input>;
    private submitBtn!: ReturnType<typeof button>;
    private resendBtn!: ReturnType<typeof button>;
    private cooldown = RESEND_COOLDOWN_S;

    constructor(private readonly ctx: AppContext, private readonly email: string, private readonly password: string) {
        super();
    }

    build(root: Node): void {
        const H = 420;
        const card = authLayout(this.ctx, root, t('verify.title'), H);
        const sent = label(card, t('verify.sent', { email: this.email }), { size: FontSize.small, color: Colors.textDim, width: FIELD_W });
        setPos(sent.node, 0, formTop(H) + 4);
        const go = () => void this.verify();
        this.codeBox = input(card, t('common.code'), FIELD_W, { numeric: true, maxLength: 6, onSubmit: go });
        this.submitBtn = button(card, t('verify.submit'), FIELD_W, 56, go);
        const y = stack([this.codeBox.node.parent!, this.submitBtn.node], formTop(H) - 30, 18);
        this.resendBtn = button(card, t('verify.resend'), 200, 36, () => void this.resend(), 'link', FontSize.small);
        setPos(this.resendBtn.node, 110, y - 40);
        const back = button(card, t('common.back'), 200, 36, () => this.ctx.nav.login(this.email), 'link', FontSize.small);
        setPos(back.node, -110, y - 40);
        this.startCooldown();
    }

    private startCooldown(): void {
        this.cooldown = RESEND_COOLDOWN_S;
        this.resendBtn.setEnabled(false);
        this.resendBtn.setText(t('verify.resendIn', { s: this.cooldown }));
        const timer = setInterval(() => {
            this.cooldown--;
            if (this.cooldown <= 0) {
                clearInterval(timer);
                this.resendBtn.setEnabled(true);
                this.resendBtn.setText(t('verify.resend'));
            } else {
                this.resendBtn.setText(t('verify.resendIn', { s: this.cooldown }));
            }
        }, 1000);
        this.onDispose(() => clearInterval(timer));
    }

    private async resend(): Promise<void> {
        if (await submit(this.ctx, this.resendBtn, () => this.ctx.auth.resend(this.email))) {
            this.ctx.views.toast(t('verify.resent'), 'success');
            this.startCooldown();
        }
    }

    private async verify(): Promise<void> {
        const code = this.codeBox.string.trim();
        if (!isOtp(code)) return formError(this.ctx, 'form.badCode');
        await submit(this.ctx, this.submitBtn, async () => {
            this.ctx.nav.signedIn(await this.ctx.auth.verify(this.email, this.password, code));
        });
    }
}
