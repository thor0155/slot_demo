// platform service, /api/platform/v1 (docs/10-platform.md): the player's
// wallet and ledger. Amounts are in cents.
import { HttpClient, ListResult } from '../net/http';
import type { PageQuery } from './gameApi';

export interface Wallet {
    user_id: string;
    balance: number;
    updated_at: string;
}

export type LedgerType = 'signup_bonus' | 'bet' | 'payout' | 'bet_rollback' | 'deposit' | 'admin_adjust';

export interface LedgerEntry {
    id: string;
    type: LedgerType;
    amount: number;
    balance_after: number;
    ref_type: string;
    ref_id: string;
    remark?: string;
    created_at: string;
}

export class PlatformApi {
    constructor(private readonly http: HttpClient) {}

    wallet(): Promise<Wallet> {
        return this.http.get('/wallet');
    }

    ledger(q: PageQuery & { type?: LedgerType }): Promise<ListResult<LedgerEntry>> {
        return this.http.list('/wallet/ledger', { ...q });
    }
}
