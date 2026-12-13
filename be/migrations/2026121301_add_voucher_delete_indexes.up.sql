-- Speed up FK ON DELETE SET NULL check when deleting vouchers in batches
CREATE INDEX IF NOT EXISTS idx_radius_auth_voucher_id
    ON radius_auth_attempts(voucher_id)
    WHERE voucher_id IS NOT NULL;

-- Speed up finance transaction cleanup when deleting vouchers or batches
CREATE INDEX IF NOT EXISTS idx_finance_transactions_tenant_source_id
    ON finance_transactions(tenant_id, source, source_id);

-- Backfill any remaining vouchers (e.g. legacy or imported) that still have batch_id IS NULL
DO $$
DECLARE
    r RECORD;
    new_batch_id UUID;
BEGIN
    FOR r IN
        SELECT tenant_id, created_at
        FROM vouchers
        WHERE batch_id IS NULL
        GROUP BY tenant_id, created_at
    LOOP
        new_batch_id := gen_random_uuid();
        UPDATE vouchers
        SET batch_id = new_batch_id
        WHERE tenant_id = r.tenant_id
          AND created_at = r.created_at
          AND batch_id IS NULL;
    END LOOP;
END $$;
