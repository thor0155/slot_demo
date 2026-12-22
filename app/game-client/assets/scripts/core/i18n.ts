// UI strings in English and Traditional Chinese. The language follows the
// browser, can be switched in the UI, and is remembered in localStorage.

export type Lang = 'en' | 'zh-TW';

const en = {
    'lang.switch': '中文',

    'common.ok': 'OK',

    'conn.reconnecting': 'Reconnecting…',
    'conn.offline': 'Offline',

    'kick.title': 'Disconnected',
    'kick.duplicate_login': 'You signed in on another device or tab.',
    'kick.banned': 'This account has been suspended.',
    'kick.maintenance': 'The game is under maintenance.',
    'kick.admin': 'You were disconnected by an administrator.',
    'kick.playHere': 'Play here',
    'kick.reconnect': 'Reconnect',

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

    'col.time': 'Time',
    'col.balance': 'Balance',
    'col.bet': 'Bet',
    'col.win': 'Win',
    'col.round': 'Round',
    'list.empty': 'Nothing here yet.',
    'list.page': 'Page {p} / {n}',
    'list.prev': '‹ Prev',
    'list.next': 'Next ›',
    'rounds.free': 'Free spin',
    'rounds.title': 'Round {id}',
    'rounds.betWin': 'Bet {bet}   Win {win}',
    'rounds.tumbles': 'Tumbles: {n}',
    'rounds.multiplier': 'Multiplier: ×{n}',
    'rounds.scatters': 'Black holes: {n}',
    'rounds.trigger': 'Free spins awarded: {n}',
    'rounds.grid': 'Starting grid',
    'balance.deposit': 'Top-up credited. Balance: {amount}',
    'balance.admin': 'Your balance was adjusted. Balance: {amount}',
    'balance.refund': 'A cancelled spin was refunded. Balance: {amount}',
    'err.NotFound': 'Not found.',

    'launch.title': 'Slot Demo',
    'launch.failed': 'The game could not start. Go back to the platform and press Play again.',
    'launch.ended': 'Your game session has ended. Go back to the platform and press Play again.',
    'launch.close': 'Close',
    'launch.closeTab': 'You can close this tab now.',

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
    'err.WalletUnavailable': 'The wallet is unavailable. Please try again.',
    'err.SpinCancelled': 'The spin was cancelled and your bet refunded.',
    'err.NetworkError': 'Cannot reach the server. Check your connection.',
    'err.Unauthorized': 'Please sign in again.',
    'err.Conflict': 'Already in progress.',
    'err.TokenExpired': 'Your session has expired. Please sign in again.',
    'err.InvalidToken': 'Your session is no longer valid. Please sign in again.',
    'err.MfaRequired': 'Enter the code from your authenticator app.',
    'err.Forbidden': 'You are not allowed to do this.',
    'err.Failure': 'Something went wrong on our side. Please try again.',
    'err.DepositLimitExceeded': 'This top-up would go over your deposit limit.',
    'err.ProviderUnavailable': 'The payment provider is unavailable. Please try again later.',
    'err.BadResponse': 'The server sent an unexpected answer.',
    'err.Timeout': 'The server did not answer in time. Please try again.',
    'err.unknown': 'Something went wrong ({code}).',

    'slot.close': 'Close',
    'slot.history': 'History',
    'slot.balance': 'Balance',
    'history.title': 'Bet history',
    'common.close': 'Close',
};

export type MessageKey = keyof typeof en;

const zhTW: Record<MessageKey, string> = {
    'lang.switch': 'EN',

    'common.ok': '確定',

    'conn.reconnecting': '重新連線中…',
    'conn.offline': '離線',

    'kick.title': '連線中斷',
    'kick.duplicate_login': '你的帳號已在其他裝置或分頁登入。',
    'kick.banned': '此帳號已被停權。',
    'kick.maintenance': '遊戲維護中。',
    'kick.admin': '你已被管理員中斷連線。',
    'kick.playHere': '在此繼續',
    'kick.reconnect': '重新連線',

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

    'col.time': '時間',
    'col.balance': '餘額',
    'col.bet': '押注',
    'col.win': '贏分',
    'col.round': '局號',
    'list.empty': '尚無紀錄。',
    'list.page': '第 {p} / {n} 頁',
    'list.prev': '‹ 上一頁',
    'list.next': '下一頁 ›',
    'rounds.free': '免費旋轉',
    'rounds.title': '局號 {id}',
    'rounds.betWin': '押注 {bet}　贏分 {win}',
    'rounds.tumbles': '消除次數：{n}',
    'rounds.multiplier': '倍數：×{n}',
    'rounds.scatters': '黑洞：{n}',
    'rounds.trigger': '獲得免費旋轉：{n} 次',
    'rounds.grid': '初始盤面',
    'balance.deposit': '儲值已入帳，餘額：{amount}',
    'balance.admin': '餘額已調整，目前餘額：{amount}',
    'balance.refund': '已取消的轉動已退款，餘額：{amount}',
    'err.NotFound': '找不到資料。',

    'launch.title': 'Slot Demo',
    'launch.failed': '遊戲無法啟動，請回到平台重新按下開始遊戲。',
    'launch.ended': '遊戲連線已結束，請回到平台重新按下開始遊戲。',
    'launch.close': '關閉',
    'launch.closeTab': '現在可以關閉這個分頁。',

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
    'err.WalletUnavailable': '錢包暫時無法使用，請稍後再試。',
    'err.SpinCancelled': '此次轉動已取消，下注已退回。',
    'err.NetworkError': '無法連線到伺服器，請檢查網路。',
    'err.Unauthorized': '請重新登入。',
    'err.Conflict': '處理中，請稍候。',
    'err.TokenExpired': '登入已逾時，請重新登入。',
    'err.InvalidToken': '登入憑證已失效，請重新登入。',
    'err.MfaRequired': '請輸入驗證器 App 上的驗證碼。',
    'err.Forbidden': '你沒有執行這項操作的權限。',
    'err.Failure': '伺服器發生錯誤，請稍後再試。',
    'err.DepositLimitExceeded': '這筆儲值會超過你的儲值上限。',
    'err.ProviderUnavailable': '金流服務暫時無法使用，請稍後再試。',
    'err.BadResponse': '伺服器回應異常。',
    'err.Timeout': '伺服器沒有及時回應，請稍後再試。',
    'err.unknown': '發生錯誤（{code}）。',

    'slot.close': '關閉',
    'slot.history': '紀錄',
    'slot.balance': '餘額',
    'history.title': '下注紀錄',
    'common.close': '關閉',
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
