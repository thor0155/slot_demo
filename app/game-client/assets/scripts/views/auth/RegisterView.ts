import { Node } from 'cc';

import type { AppContext } from '../../core/context';
import { isEmail, isStrongPassword } from '../../core/format';
import { t } from '../../core/i18n';
import { View } from '../../core/ViewManager';
import { Colors, FontSize } from '../../ui/theme';
import { button, input, label, setPos, stack } from '../../ui/widgets';
import { authLayout, FIELD_W, formError, formTop, submit } from './common';

export class RegisterView extends View {
    private emailBox!: ReturnType<typeof input>;
    private nicknameBox!: ReturnType<typeof input>;
    private passwordBox!: ReturnType<typeof input>;
    private confirmBox!: ReturnType<typeof input>;
    private submitBtn!: ReturnType<typeof button>;

    constructor(private readonly ctx: AppContext) {
        super();
    }

    build(root: Node): void {
        const H = 560;
        const card = authLayout(this.ctx, root, t('register.title'), H);
        const go = () => void this.register();
        this.emailBox = input(card, t('common.email'), FIELD_W, { email: true });
        this.nicknameBox = input(card, t('common.nickname'), FIELD_W, { maxLength: 64 });
        this.passwordBox = input(card, t('common.password'), FIELD_W, { password: true, maxLength: 128 });
        this.confirmBox = input(card, t('common.confirmPassword'), FIELD_W, { password: true, maxLength: 128, onSubmit: go });
        this.submitBtn = button(card, t('register.submit'), FIELD_W, 56, go);
        const y = stack([
            this.emailBox.node.parent!, this.nicknameBox.node.parent!, this.passwordBox.node.parent!,
            this.confirmBox.node.parent!, this.submitBtn.node,
        ], formTop(H), 14);
        const hint = label(card, t('register.passwordHint'), { size: FontSize.small, color: Colors.textDim, width: FIELD_W });
        setPos(hint.node, 0, y - 22);
        const back = button(card, t('register.haveAccount'), 360, 36, () => this.ctx.nav.login(), 'link', FontSize.small);
        setPos(back.node, 0, y - 56);
    }

    private async register(): Promise<void> {
        const email = this.emailBox.string.trim();
        const nickname = this.nicknameBox.string.trim();
        const password = this.passwordBox.string;
        if (!email || !nickname || !password) return formError(this.ctx, 'form.required');
        if (!isEmail(email)) return formError(this.ctx, 'form.badEmail');
        if (!isStrongPassword(password)) return formError(this.ctx, 'err.WeakPassword');
        if (password !== this.confirmBox.string) return formError(this.ctx, 'form.mismatch');
        await submit(this.ctx, this.submitBtn, async () => {
            await this.ctx.auth.register(email, password, nickname);
            this.ctx.nav.verifyEmail(email, password);
        });
    }
}
