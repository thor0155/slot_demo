// Texts in English and Traditional Chinese. The language follows the
// browser, can be switched in the header, and is remembered in localStorage.
import { createContext, useCallback, useContext, useMemo, useState, type ReactNode } from 'react';
import { ApiError, ClientCode } from './api/errors';

const en = {
    'app.title': 'Slot Demo',
    'app.virtual': 'All credits are virtual. No real money is involved.',
    'nav.lobby': 'Lobby',
    'nav.member': 'Member center',
    'nav.topup': 'Top up',
    'nav.signout': 'Sign out',
    'nav.resetPending': 'A request to turn off two-step verification takes effect after {due}.',
    'nav.resetReview': 'Review',
    'nav.balance': 'Balance',
    'lang.switch': '中文',
    'app.tagline': 'Spin, win and top up, all with virtual credits.',
    'lobby.welcome': 'Welcome back, {name}',
    'lobby.subtitle': 'Pick a game to start playing.',
    'topup.credits': '{credits} credits',
    'topup.status': 'Your order',
    'security.scan': 'Scan the QR code with your authenticator app, or type the key below. Then enter the code the app shows.',
    'table.order': 'Order',
    'table.credits': 'Credits',

    'form.email': 'Email',
    'form.password': 'Password',
    'form.nickname': 'Nickname',
    'form.code': 'Code',
    'form.recoveryCode': 'Recovery code',
    'form.newPassword': 'New password',
    'form.oldPassword': 'Current password',
    'form.save': 'Save',
    'form.cancel': 'Cancel',

    'login.title': 'Sign in',
    'login.submit': 'Sign in',
    'login.register': 'Create an account',
    'login.forgot': 'Forgot password?',
    'login.mfa': 'Enter the code from your authenticator app.',
    'login.mfaSubmit': 'Verify',
    'login.recovery': 'Enter one of your recovery codes. Each code works once.',
    'login.useRecovery': 'Use a recovery code',
    'login.useApp': 'Use the authenticator app',
    'login.expired': 'Your session has ended. Please sign in again.',
    'login.reset': 'Password changed. Please sign in.',
    'login.noCodes': 'No recovery codes either?',
    'login.resetExplain':
        'Without the app and without a recovery code, you can ask to turn two-step verification off. For your safety it waits 72 hours: we email you, and you can cancel it from any device where you are signed in. After that, sign in with your password alone.',
    'login.resetSubmit': 'Ask to turn it off',
    'login.resetPending': 'Two-step verification turns off at your first sign-in after {due}. We emailed you about it.',

    'register.title': 'Create an account',
    'register.submit': 'Create account',
    'register.hint': 'Password: 8–128 characters with letters and digits.',
    'register.verifyTitle': 'Verify your email',
    'register.verifyHint': 'We sent a 6-digit code to {email}.',
    'register.verify': 'Verify',
    'register.resend': 'Send a new code',
    'register.resent': 'A new code is on its way.',
    'register.haveAccount': 'Already have an account? Sign in',

    'forgot.title': 'Reset your password',
    'forgot.send': 'Send code',
    'forgot.sent': 'If the email is registered, a code is on its way.',
    'forgot.submit': 'Reset password',
    'forgot.back': 'Back to sign in',

    'lobby.announcements': 'Announcements',
    'lobby.games': 'Games',
    'lobby.play': 'Play',
    'lobby.maintenance': 'Maintenance',
    'lobby.empty': 'No games available.',
    'play.back': 'Back to the lobby',

    'member.profile': 'Profile',
    'member.security': 'Security',
    'member.wallet': 'Wallet history',
    'member.bets': 'Bet history',
    'member.topup': 'Top up',
    'member.limits': 'Deposit limits',

    'profile.email': 'Email',
    'profile.status': 'Status',
    'profile.twoStep': 'Two-step verification',
    'profile.on': 'On',
    'profile.off': 'Off',
    'profile.since': 'Member since',
    'profile.lastLogin': 'Last sign-in',
    'profile.saved': 'Nickname saved.',

    'security.password': 'Change password',
    'security.passwordHint': 'Every other session is signed out.',
    'security.passwordDone': 'Password changed.',
    'security.totp': 'Two-step verification',
    'security.totpOn': 'Two-step verification is on.',
    'security.totpOff': 'Two-step verification is off.',
    'security.setup': 'Set up',
    'security.enable': 'Turn on',
    'security.disable': 'Turn off',
    'security.disableHint': 'Enter a code from your authenticator app to turn it off.',
    'security.disableRecoveryHint': 'Lost your authenticator app? Enter a recovery code to turn it off.',
    'security.codesTitle': 'Save your recovery codes',
    'security.codesHint':
        'If you lose your authenticator app, sign in with one of these codes; each works once. They are shown only now: copy, download or print them and keep them somewhere safe.',
    'security.copy': 'Copy',
    'security.copied': 'Copied.',
    'security.copyFailed': 'Could not copy. Download the codes instead.',
    'security.download': 'Download',
    'security.saved': "I've saved them",
    'security.print': 'Print',
    'security.printTitle': 'Slot Demo recovery codes for {email}',
    'security.printHint': 'Each code works once. Keep this page somewhere safe, away from your phone.',
    'security.confirmTitle': 'Check that your codes are saved',
    'security.confirmHint': 'From your saved copy, not this page, enter code number {n}.',
    'security.confirmCode': 'Code {n}',
    'security.confirm': 'Confirm',
    'security.confirmWrong': 'That is not code {n}. Check your saved copy, or show the codes again.',
    'security.showAgain': 'Show the codes again',
    'security.codesLeft': 'Recovery codes left: {n}',
    'security.codesLow': 'Few recovery codes are left. Make a new set.',
    'security.newCodes': 'New recovery codes',
    'security.reenroll': 'You signed in with a recovery code. Until {until} you can set up a new authenticator app in place of the lost one, without a code from it.',
    'security.reenrollStart': 'Set up a new authenticator',
    'security.replace': 'Replace authenticator',
    'security.newCodesHint': 'Enter a code from your authenticator app. Your current recovery codes stop working.',
    'security.resetPending':
        'Someone asked to turn off two-step verification. It takes effect at the first sign-in after {due}. If it was not you, cancel it and change your password.',
    'security.resetCancel': 'Cancel the request',
    'security.resetCancelled': 'The request was cancelled. Two-step verification stays on.',
    'security.resetDone': 'Two-step verification was turned off, as you asked. Turn it on again below.',

    'table.time': 'Time',
    'table.type': 'Type',
    'table.amount': 'Amount',
    'table.balance': 'Balance',
    'table.game': 'Game',
    'table.round': 'Round',
    'table.bet': 'Bet',
    'table.win': 'Win',
    'table.status': 'Status',
    'table.empty': 'Nothing yet.',
    'table.allTypes': 'All types',

    'round.open': 'In progress',
    'round.closed': 'Settled',

    'ledger.type.signup_bonus': 'Signup bonus',
    'ledger.type.bet': 'Bet',
    'ledger.type.payout': 'Payout',
    'ledger.type.bet_rollback': 'Refund',
    'ledger.type.deposit': 'Top-up',
    'ledger.type.bonus': 'Bonus',
    'ledger.type.admin_adjust': 'Adjustment',

    'topup.choose': 'Choose a pack',
    'topup.price': 'NT$ {price}',
    'topup.buy': 'Buy',
    'topup.pay': 'Open payment page',
    'topup.order': 'Order {id}: {status}',
    'topup.credited': 'Top-up credited.',
    'topup.recent': 'Recent top-ups',
    'topup.room': 'You can still top up NT$ {room} under your deposit limits.',
    'topup.limits': 'Deposit limits',
    'topup.overLimit': 'Over your limit',
    'limits.title': 'Deposit limits',
    'limits.hint': 'Top-ups count over the last 24 hours, 7 days and 30 days, including orders still waiting for payment. A lower limit applies at once; a higher one, or removing yours, only after {hours} hours.',
    'limits.period': 'Period',
    'limits.limit': 'Limit',
    'limits.used': 'Used',
    'limits.remaining': 'Remaining',
    'limits.daily': '24 hours',
    'limits.weekly': '7 days',
    'limits.monthly': '30 days',
    'limits.platform': "the platform's",
    'limits.none': 'none of yours',
    'limits.pending': 'Changes to {limit} at {at}',
    'limits.own': 'Your own limits',
    'limits.ownHint': "Leave one empty to use only the platform's limit.",
    'limits.ownField': '{period} (at most {max})',
    'limits.saved': 'Saved.',
    'order.status.pending': 'waiting for payment',
    'order.status.paid': 'paid, crediting',
    'order.status.credited': 'credited',
    'order.status.failed': 'failed',
    'order.status.expired': 'expired',

    'err.InvalidRequest': 'Request rejected.',
    'err.NotFound': 'Not found.',
    'err.InvalidCredentials': 'Wrong email or password.',
    'err.InvalidOTP': 'Wrong code.',
    'err.InvalidPassword': 'Wrong password.',
    'err.WeakPassword': 'Use 8–128 characters with letters and digits.',
    'err.EmailNotVerified': 'Please verify your email first.',
    'err.AccountBanned': 'This account has been suspended.',
    'err.AccountLocked': 'Account locked. Try again later.',
    'err.TooManyRequests': 'Too many attempts. Please wait a moment.',
    'err.Maintenance': 'Under maintenance. Please try again later.',
    'err.DepositLimitExceeded': 'This top-up would go over your deposit limit.',
    'err.ProviderUnavailable': 'The payment provider is unavailable. Please try again later.',
    'err.Conflict': 'Already in progress.',
    'err.Unauthorized': 'Please sign in again.',
    'err.NetworkError': 'Cannot reach the server. Check your connection.',
    'err.BadResponse': 'The server sent an unexpected answer.',
    'err.unknown': 'Something went wrong ({code}).',
};

export type MessageKey = keyof typeof en;

const zh: Record<MessageKey, string> = {
    'app.title': 'Slot Demo',
    'app.virtual': '所有點數皆為虛擬點數，不涉及真實金錢。',
    'nav.lobby': '大廳',
    'nav.member': '會員中心',
    'nav.topup': '儲值',
    'nav.signout': '登出',
    'nav.resetPending': '有一項關閉兩步驟驗證的申請，將於 {due} 之後生效。',
    'nav.resetReview': '查看',
    'nav.balance': '餘額',
    'lang.switch': 'English',
    'app.tagline': '旋轉、贏分、儲值，全部使用虛擬點數。',
    'lobby.welcome': '歡迎回來，{name}',
    'lobby.subtitle': '選一款遊戲開始玩吧。',
    'topup.credits': '{credits} 點',
    'topup.status': '你的訂單',
    'security.scan': '用驗證器 App 掃描 QR code，或輸入下方的金鑰，再填入 App 顯示的驗證碼。',
    'table.order': '訂單',
    'table.credits': '點數',

    'form.email': 'Email',
    'form.password': '密碼',
    'form.nickname': '暱稱',
    'form.code': '驗證碼',
    'form.recoveryCode': '救援碼',
    'form.newPassword': '新密碼',
    'form.oldPassword': '目前密碼',
    'form.save': '儲存',
    'form.cancel': '取消',

    'login.title': '登入',
    'login.submit': '登入',
    'login.register': '註冊新帳號',
    'login.forgot': '忘記密碼？',
    'login.mfa': '請輸入驗證器 App 顯示的驗證碼。',
    'login.mfaSubmit': '驗證',
    'login.recovery': '請輸入一組救援碼，每組只能使用一次。',
    'login.useRecovery': '改用救援碼',
    'login.useApp': '改用驗證器 App',
    'login.expired': '登入已失效，請重新登入。',
    'login.reset': '密碼已重設，請重新登入。',
    'login.noCodes': '也沒有救援碼？',
    'login.resetExplain':
        '沒有驗證器 App 也沒有救援碼時，可以申請關閉兩步驟驗證。為了安全，申請要等待 72 小時：我們會寄信通知您，期間可以從任何已登入的裝置取消。之後只用密碼就能登入。',
    'login.resetSubmit': '申請關閉',
    'login.resetPending': '兩步驟驗證將於 {due} 之後的第一次登入時關閉，我們已寄信通知您。',

    'register.title': '註冊新帳號',
    'register.submit': '建立帳號',
    'register.hint': '密碼需 8–128 個字元，並包含英文字母與數字。',
    'register.verifyTitle': '驗證 Email',
    'register.verifyHint': '我們已寄送 6 位數驗證碼到 {email}。',
    'register.verify': '驗證',
    'register.resend': '重新寄送驗證碼',
    'register.resent': '已重新寄出驗證碼。',
    'register.haveAccount': '已經有帳號？登入',

    'forgot.title': '重設密碼',
    'forgot.send': '寄送驗證碼',
    'forgot.sent': '若此 Email 已註冊，驗證碼已寄出。',
    'forgot.submit': '重設密碼',
    'forgot.back': '返回登入',

    'lobby.announcements': '公告',
    'lobby.games': '遊戲',
    'lobby.play': '開始遊戲',
    'lobby.maintenance': '維護中',
    'lobby.empty': '目前沒有可玩的遊戲。',
    'play.back': '回到大廳',

    'member.profile': '個人資料',
    'member.security': '安全設定',
    'member.wallet': '帳變紀錄',
    'member.bets': '下注紀錄',
    'member.topup': '儲值',
    'member.limits': '儲值上限',

    'profile.email': 'Email',
    'profile.status': '狀態',
    'profile.twoStep': '兩步驟驗證',
    'profile.on': '已啟用',
    'profile.off': '未啟用',
    'profile.since': '註冊時間',
    'profile.lastLogin': '上次登入',
    'profile.saved': '暱稱已儲存。',

    'security.password': '變更密碼',
    'security.passwordHint': '其他所有登入都會被登出。',
    'security.passwordDone': '密碼已變更。',
    'security.totp': '兩步驟驗證',
    'security.totpOn': '兩步驟驗證已啟用。',
    'security.totpOff': '兩步驟驗證未啟用。',
    'security.setup': '開始設定',
    'security.enable': '啟用',
    'security.disable': '停用',
    'security.disableHint': '輸入驗證器 App 的驗證碼即可停用。',
    'security.disableRecoveryHint': '遺失驗證器 App？輸入一組救援碼即可停用。',
    'security.codesTitle': '請保存救援碼',
    'security.codesHint': '遺失驗證器 App 時，可以用其中一組救援碼登入，每組只能用一次。救援碼只會顯示這一次，請複製、下載或列印後妥善保存。',
    'security.copy': '複製',
    'security.copied': '已複製。',
    'security.copyFailed': '無法複製，請改用下載。',
    'security.download': '下載',
    'security.saved': '我已保存',
    'security.print': '列印',
    'security.printTitle': 'Slot Demo 救援碼：{email}',
    'security.printHint': '每組只能用一次。請把這張紙放在安全的地方，不要和手機放在一起。',
    'security.confirmTitle': '確認救援碼已保存',
    'security.confirmHint': '請從你保存的那份（不是這個頁面）輸入第 {n} 組救援碼。',
    'security.confirmCode': '第 {n} 組',
    'security.confirm': '確認',
    'security.confirmWrong': '這不是第 {n} 組。請檢查你保存的那份，或重新顯示救援碼。',
    'security.showAgain': '重新顯示救援碼',
    'security.codesLeft': '剩餘救援碼：{n} 組',
    'security.codesLow': '救援碼所剩不多，請重新產生一組。',
    'security.newCodes': '重新產生救援碼',
    'security.reenroll': '您剛以救援碼登入。在 {until} 之前，可以直接設定新的驗證器 App 取代遺失的那一個，不需要舊驗證器的驗證碼。',
    'security.reenrollStart': '設定新的驗證器',
    'security.replace': '更換驗證器',
    'security.newCodesHint': '輸入驗證器 App 的驗證碼。目前的救援碼會隨即作廢。',
    'security.resetPending': '有人申請關閉兩步驟驗證，將於 {due} 之後的第一次登入時生效。若不是您申請的，請取消並變更密碼。',
    'security.resetCancel': '取消申請',
    'security.resetCancelled': '申請已取消，兩步驟驗證維持開啟。',
    'security.resetDone': '已依您的申請關閉兩步驟驗證，請在下方重新啟用。',

    'table.time': '時間',
    'table.type': '類型',
    'table.amount': '金額',
    'table.balance': '餘額',
    'table.game': '遊戲',
    'table.round': '局號',
    'table.bet': '下注',
    'table.win': '派彩',
    'table.status': '狀態',
    'table.empty': '目前沒有資料。',
    'table.allTypes': '全部類型',

    'round.open': '進行中',
    'round.closed': '已結算',

    'ledger.type.signup_bonus': '註冊禮金',
    'ledger.type.bet': '下注',
    'ledger.type.payout': '派彩',
    'ledger.type.bet_rollback': '退款',
    'ledger.type.deposit': '儲值',
    'ledger.type.bonus': '贈點',
    'ledger.type.admin_adjust': '人工調整',

    'topup.choose': '選擇儲值方案',
    'topup.price': 'NT$ {price}',
    'topup.buy': '購買',
    'topup.pay': '開啟付款頁面',
    'topup.order': '訂單 {id}：{status}',
    'topup.credited': '儲值已入帳。',
    'topup.recent': '最近的儲值',
    'topup.room': '依你的儲值上限，目前還能儲值 NT$ {room}。',
    'topup.limits': '儲值上限',
    'topup.overLimit': '超過上限',
    'limits.title': '儲值上限',
    'limits.hint': '儲值金額以最近 24 小時、7 天、30 天累計，尚未付款的訂單也算在內。調低上限立即生效；調高或取消自訂上限，要 {hours} 小時後才生效。',
    'limits.period': '期間',
    'limits.limit': '上限',
    'limits.used': '已用',
    'limits.remaining': '剩餘',
    'limits.daily': '24 小時',
    'limits.weekly': '7 天',
    'limits.monthly': '30 天',
    'limits.platform': '平台上限',
    'limits.none': '不自訂',
    'limits.pending': '將於 {at} 改為 {limit}',
    'limits.own': '自訂上限',
    'limits.ownHint': '留空表示只套用平台上限。',
    'limits.ownField': '{period}（最多 {max}）',
    'limits.saved': '已儲存。',
    'order.status.pending': '等待付款',
    'order.status.paid': '已付款，入帳中',
    'order.status.credited': '已入帳',
    'order.status.failed': '付款失敗',
    'order.status.expired': '已逾期',

    'err.InvalidRequest': '請求無效。',
    'err.NotFound': '找不到資料。',
    'err.InvalidCredentials': 'Email 或密碼錯誤。',
    'err.InvalidOTP': '驗證碼錯誤。',
    'err.InvalidPassword': '密碼錯誤。',
    'err.WeakPassword': '密碼需 8–128 個字元，並包含英文字母與數字。',
    'err.EmailNotVerified': '請先完成 Email 驗證。',
    'err.AccountBanned': '此帳號已被停權。',
    'err.AccountLocked': '帳號已鎖定，請稍後再試。',
    'err.TooManyRequests': '嘗試次數過多，請稍候再試。',
    'err.Maintenance': '維護中，請稍後再試。',
    'err.DepositLimitExceeded': '這筆儲值會超過你的儲值上限。',
    'err.ProviderUnavailable': '金流服務暫時無法使用，請稍後再試。',
    'err.Conflict': '處理中，請稍候。',
    'err.Unauthorized': '請重新登入。',
    'err.NetworkError': '無法連線到伺服器，請檢查網路。',
    'err.BadResponse': '伺服器回應異常。',
    'err.unknown': '發生錯誤（{code}）。',
};

export type Lang = 'en' | 'zh-TW';
export const messages: Record<Lang, Record<MessageKey, string>> = { en, 'zh-TW': zh };

const STORAGE_KEY = 'slotdemo.platform.lang';

export function initialLang(): Lang {
    const saved = globalThis.localStorage?.getItem(STORAGE_KEY);
    if (saved === 'en' || saved === 'zh-TW') return saved;
    return globalThis.navigator?.language?.toLowerCase().startsWith('zh') ? 'zh-TW' : 'en';
}

export type Translate = (key: MessageKey, vars?: Record<string, string | number>) => string;

export function translator(lang: Lang): Translate {
    return (key, vars) => {
        let s = messages[lang][key] ?? key;
        for (const [k, v] of Object.entries(vars ?? {})) s = s.replaceAll(`{${k}}`, String(v));
        return s;
    };
}

/** The message for an error: its code's text, or the generic one naming the code. */
export function errorText(t: Translate, err: unknown): string {
    const code = err instanceof ApiError ? err.code : ClientCode.Network;
    const key = `err.${code}` as MessageKey;
    return key in en ? t(key) : t('err.unknown', { code });
}

interface I18n {
    lang: Lang;
    t: Translate;
    setLang: (l: Lang) => void;
}

const Ctx = createContext<I18n | null>(null);

export function I18nProvider({ children, lang: start }: { children: ReactNode; lang?: Lang }) {
    const [lang, set] = useState<Lang>(start ?? initialLang);
    const setLang = useCallback((l: Lang) => {
        globalThis.localStorage?.setItem(STORAGE_KEY, l);
        set(l);
    }, []);
    const value = useMemo(() => ({ lang, t: translator(lang), setLang }), [lang, setLang]);
    return <Ctx.Provider value={value}>{children}</Ctx.Provider>;
}

export function useI18n(): I18n {
    const v = useContext(Ctx);
    if (!v) throw new Error('useI18n outside I18nProvider');
    return v;
}
