// UI strings in English and Traditional Chinese. The language follows the
// browser, can be switched in the UI, and is remembered in localStorage.

export type Lang = 'en' | 'zh-TW';

const en = {
    'app.title': 'Slot Demo',
    'app.virtual': 'All credits are virtual. No real money.',
    'lang.switch': '中文',

    'common.email': 'Email',
    'common.password': 'Password',
    'common.confirmPassword': 'Confirm password',
    'common.nickname': 'Nickname',
    'common.code': '6-digit code',
    'common.back': 'Back',
    'common.ok': 'OK',
    'common.cancel': 'Cancel',
    'common.comingSoon': 'Coming soon',

    'login.title': 'Sign in',
    'login.submit': 'Sign in',
    'login.register': 'Create an account',
    'login.forgot': 'Forgot password?',

    'register.title': 'Create an account',
    'register.submit': 'Register',
    'register.haveAccount': 'Already have an account? Sign in',
    'register.passwordHint': '8–128 characters, letters and digits',

    'verify.title': 'Verify your email',
    'verify.sent': 'We sent a code to {email}',
    'verify.submit': 'Verify',
    'verify.resend': 'Resend code',
    'verify.resendIn': 'Resend in {s}s',
    'verify.resent': 'A new code is on its way',

    'mfa.title': 'Two-step verification',
    'mfa.hint': 'Enter the code from your authenticator app',
    'mfa.submit': 'Confirm',

    'forgot.title': 'Reset password',
    'forgot.send': 'Send code',
    'forgot.sent': 'If {email} is registered, a code is on its way',
    'forgot.newPassword': 'New password',
    'forgot.submit': 'Reset password',
    'forgot.done': 'Password changed. Sign in with the new password.',

    'lobby.balance': 'Balance',
    'lobby.play': 'Play',
    'lobby.member': 'Member center',
    'lobby.deposit': 'Top up',
    'lobby.logout': 'Sign out',
    'lobby.maintenance': 'Under maintenance: spins are paused.',
    'lobby.freeSpins': '{n} free spins waiting',
    'lobby.games': 'Games',

    'conn.connecting': 'Connecting…',
    'conn.reconnecting': 'Reconnecting…',
    'conn.open': 'Online',
    'conn.offline': 'Offline',

    'kick.title': 'Disconnected',
    'kick.duplicate_login': 'You signed in on another device or tab.',
    'kick.banned': 'This account has been suspended.',
    'kick.maintenance': 'The game is under maintenance.',
    'kick.admin': 'You were disconnected by an administrator.',
    'kick.playHere': 'Play here',
    'kick.reconnect': 'Reconnect',

    'slot.back': 'Lobby',
    'slot.spin': 'SPIN',
    'slot.stop': 'STOP ({n})',
    'slot.auto': 'Auto {n}',
    'slot.turboOn': 'Turbo: On',
    'slot.turboOff': 'Turbo: Off',
    'slot.bet': 'Total bet',
    'slot.win': 'Win',
    'slot.paytable': 'Paytable',
    'slot.free': 'FREE SPINS',
    'slot.freeSpin': 'FREE SPIN',
    'slot.freeLeft': 'Spins left: {n}',
    'slot.freeMult': 'Multiplier: ×{n}',
    'slot.freeWin': 'Feature win: {amount}',
    'slot.freeStart': '{n} free spins!',
    'slot.freeMore': '+{n} free spins',
    'slot.freeResume': 'Resuming {n} free spins',
    'slot.freeEnd': 'Free spins won {amount}',
    'slot.multiplier': '×{n} multiplier',
    'slot.scatter': 'Black holes pay {amount}',
    'slot.maxWin': 'Max win reached',
    'slot.loading': 'Loading…',
    'pay.title': 'Paytable',
    'pay.forBet': 'Pays for a total bet of {bet}',
    'pay.symbol': 'Symbol',
    'pay.rules1': '{n} or more of the same symbol anywhere on the grid win. Winning symbols disappear and new ones fall in, until nothing wins.',
    'pay.rules2': 'Multiplier orbs (×2 to ×100) left on the grid add up and multiply the tumble win. In free spins the multiplier keeps growing.',
    'pay.rules3': 'Black holes pay {pays} the total bet; 4+ award {n} free spins, 3+ during free spins add {m} more.',
    'pay.rules4': 'Max win {x}× the total bet. RTP {rtp}%. All wins are decided by the server.',
    'err.InvalidRequest': 'Request rejected.',
    'err.ConnectionClosed': 'Connection closed.',

    'session.expired': 'Your session has ended. Please sign in again.',

    'err.InvalidCredentials': 'Wrong email or password.',
    'err.InvalidOTP': 'Wrong code.',
    'err.InvalidPassword': 'Wrong password.',
    'err.WeakPassword': 'Use 8–128 characters with letters and digits.',
    'err.EmailNotVerified': 'Please verify your email first.',
    'err.AccountBanned': 'This account has been suspended.',
    'err.AccountLocked': 'Account locked. Try again later.',
    'err.TooManyRequests': 'Too many attempts. Please wait a moment.',
    'err.Maintenance': 'Under maintenance. Please try again later.',
    'err.InsufficientBalance': 'Not enough balance.',
    'err.NetworkError': 'Cannot reach the server. Check your connection.',
    'err.Unauthorized': 'Please sign in again.',
    'err.Conflict': 'Already in progress.',
    'err.unknown': 'Something went wrong ({code}).',
    'form.required': 'Please fill in every field.',
    'form.badEmail': 'Enter a valid email address.',
    'form.mismatch': 'The passwords do not match.',
    'form.badCode': 'Enter the 6-digit code.',
};

export type MessageKey = keyof typeof en;

const zhTW: Record<MessageKey, string> = {
    'app.title': 'Slot Demo',
    'app.virtual': '所有點數皆為虛擬點數，不涉及真實金錢。',
    'lang.switch': 'EN',

    'common.email': 'Email',
    'common.password': '密碼',
    'common.confirmPassword': '確認密碼',
    'common.nickname': '暱稱',
    'common.code': '6 位數驗證碼',
    'common.back': '返回',
    'common.ok': '確定',
    'common.cancel': '取消',
    'common.comingSoon': '即將推出',

    'login.title': '登入',
    'login.submit': '登入',
    'login.register': '建立帳號',
    'login.forgot': '忘記密碼？',

    'register.title': '建立帳號',
    'register.submit': '註冊',
    'register.haveAccount': '已有帳號？登入',
    'register.passwordHint': '8–128 個字元，需包含英文字母與數字',

    'verify.title': '驗證 Email',
    'verify.sent': '驗證碼已寄至 {email}',
    'verify.submit': '驗證',
    'verify.resend': '重新寄送',
    'verify.resendIn': '{s} 秒後可重寄',
    'verify.resent': '新的驗證碼已寄出',

    'mfa.title': '兩步驟驗證',
    'mfa.hint': '輸入驗證器 App 上的驗證碼',
    'mfa.submit': '確認',

    'forgot.title': '重設密碼',
    'forgot.send': '寄送驗證碼',
    'forgot.sent': '若 {email} 已註冊，驗證碼已寄出',
    'forgot.newPassword': '新密碼',
    'forgot.submit': '重設密碼',
    'forgot.done': '密碼已變更，請以新密碼登入。',

    'lobby.balance': '餘額',
    'lobby.play': '開始遊戲',
    'lobby.member': '會員中心',
    'lobby.deposit': '儲值',
    'lobby.logout': '登出',
    'lobby.maintenance': '維護中：暫停轉動。',
    'lobby.freeSpins': '尚有 {n} 次免費旋轉',
    'lobby.games': '遊戲',

    'conn.connecting': '連線中…',
    'conn.reconnecting': '重新連線中…',
    'conn.open': '已連線',
    'conn.offline': '離線',

    'kick.title': '連線中斷',
    'kick.duplicate_login': '你的帳號已在其他裝置或分頁登入。',
    'kick.banned': '此帳號已被停權。',
    'kick.maintenance': '遊戲維護中。',
    'kick.admin': '你已被管理員中斷連線。',
    'kick.playHere': '在此繼續',
    'kick.reconnect': '重新連線',

    'slot.back': '大廳',
    'slot.spin': '旋轉',
    'slot.stop': '停止（{n}）',
    'slot.auto': '自動 {n}',
    'slot.turboOn': '加速：開',
    'slot.turboOff': '加速：關',
    'slot.bet': '總押注',
    'slot.win': '贏分',
    'slot.paytable': '賠率表',
    'slot.free': '免費旋轉',
    'slot.freeSpin': '免費旋轉',
    'slot.freeLeft': '剩餘次數：{n}',
    'slot.freeMult': '累積倍數：×{n}',
    'slot.freeWin': '免費遊戲贏分：{amount}',
    'slot.freeStart': '獲得 {n} 次免費旋轉！',
    'slot.freeMore': '再加 {n} 次免費旋轉',
    'slot.freeResume': '繼續剩餘的 {n} 次免費旋轉',
    'slot.freeEnd': '免費遊戲共贏得 {amount}',
    'slot.multiplier': '×{n} 倍',
    'slot.scatter': '黑洞獎金 {amount}',
    'slot.maxWin': '已達最高贏分',
    'slot.loading': '載入中…',
    'pay.title': '賠率表',
    'pay.forBet': '以總押注 {bet} 計算',
    'pay.symbol': '圖示',
    'pay.rules1': '同一圖示在盤面任意位置出現 {n} 個以上即得獎。得獎圖示消除後上方圖示落下補滿，直到沒有新的得獎為止。',
    'pay.rules2': '留在盤面上的倍數球（×2 至 ×100）加總後乘上連消贏分；免費遊戲中倍數會持續累積。',
    'pay.rules3': '黑洞依數量獲得總押注的 {pays}；4 個以上贏得 {n} 次免費旋轉，免費遊戲中 3 個以上再加 {m} 次。',
    'pay.rules4': '最高贏分為總押注的 {x} 倍，RTP {rtp}%。所有結果皆由伺服器決定。',
    'err.InvalidRequest': '請求無效。',
    'err.ConnectionClosed': '連線已中斷。',

    'session.expired': '登入已失效，請重新登入。',

    'err.InvalidCredentials': 'Email 或密碼錯誤。',
    'err.InvalidOTP': '驗證碼錯誤。',
    'err.InvalidPassword': '密碼錯誤。',
    'err.WeakPassword': '密碼需 8–128 個字元，並包含英文字母與數字。',
    'err.EmailNotVerified': '請先完成 Email 驗證。',
    'err.AccountBanned': '此帳號已被停權。',
    'err.AccountLocked': '帳號已鎖定，請稍後再試。',
    'err.TooManyRequests': '嘗試次數過多，請稍候再試。',
    'err.Maintenance': '維護中，請稍後再試。',
    'err.InsufficientBalance': '餘額不足。',
    'err.NetworkError': '無法連線到伺服器，請檢查網路。',
    'err.Unauthorized': '請重新登入。',
    'err.Conflict': '處理中，請稍候。',
    'err.unknown': '發生錯誤（{code}）。',
    'form.required': '請填寫所有欄位。',
    'form.badEmail': '請輸入有效的 Email。',
    'form.mismatch': '兩次輸入的密碼不一致。',
    'form.badCode': '請輸入 6 位數驗證碼。',
};

const tables: Record<Lang, Record<MessageKey, string>> = { en, 'zh-TW': zhTW };
const STORAGE_KEY = 'slotdemo.lang';

function detect(): Lang {
    try {
        const saved = globalThis.localStorage?.getItem(STORAGE_KEY);
        if (saved === 'en' || saved === 'zh-TW') return saved;
    } catch {
        // storage unavailable
    }
    const nav = (globalThis as { navigator?: { language?: string } }).navigator?.language ?? '';
    return nav.toLowerCase().startsWith('zh') ? 'zh-TW' : 'en';
}

let lang: Lang = detect();

export function currentLang(): Lang {
    return lang;
}

export function setLang(l: Lang): void {
    lang = l;
    try {
        globalThis.localStorage?.setItem(STORAGE_KEY, l);
    } catch {
        // storage unavailable
    }
}

export function t(key: MessageKey, params?: Record<string, string | number>): string {
    let s = tables[lang][key] ?? en[key] ?? key;
    if (params) {
        for (const [k, v] of Object.entries(params)) {
            s = s.split(`{${k}}`).join(String(v));
        }
    }
    return s;
}

/** A user-facing message for an error code, falling back to the code itself. */
export function errorText(code: string): string {
    const key = `err.${code}` as MessageKey;
    return key in en ? t(key) : t('err.unknown', { code });
}
