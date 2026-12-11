import { Node } from 'cc';

import type { AppContext } from '../../core/context';
import { isOtp } from '../../core/format';
import { t } from '../../core/i18n';
import { View } from '../../core/ViewManager';
import { Colors, FontSize } from '../../ui/theme';
import { button, input, label, setPos, stack } from '../../ui/widgets';
import { authLayout, FIELD_W, formError, formTop, submit } from './common';

export class MfaView extends View {
    private codeBox!: ReturnType<typeof input>;
    private submitBtn!: ReturnType<typeof button>;

    constructor(private readonly ctx: AppContext, private readonly mfaToken: string) {
        super();
    }

    build(root: Node): void {
        const H = 400;
        const card = authLayout(this.ctx, root, t('mfa.title'), H);
        const hint = label(card, t('mfa.hint'), { size: FontSize.small, color: Colors.textDim, width: FIELD_W });
        setPos(hint.node, 0, formTop(H) + 4);
        const go = () => void this.confirm();
        this.codeBox = input(card, t('common.code'), FIELD_W, { numeric: true, maxLength: 6, onSubmit: go });
        this.submitBtn = button(card, t('mfa.submit'), FIELD_W, 56, go);
        const y = stack([this.codeBox.node.parent!, this.submitBtn.node], formTop(H) - 30, 18);
        const back = button(card, t('common.back'), 200, 36, () => this.ctx.nav.login(), 'link', FontSize.small);
        setPos(back.node, 0, y - 40);
    }

    private async confirm(): Promise<void> {
        const code = this.codeBox.string.trim();
        if (!isOtp(code)) return formError(this.ctx, 'form.badCode');
        await submit(this.ctx, this.submitBtn, async () => {
            this.ctx.nav.signedIn(await this.ctx.auth.loginMfa(this.mfaToken, code));
        });
    }
}
