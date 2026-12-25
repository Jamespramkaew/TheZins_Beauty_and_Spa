-- ลบระดับลูกค้า credit เหลือ general / vip ลูกค้า credit เดิมกลายเป็น vip
-- ไม่เกี่ยวกับวงเงินในบิล (order_items.item_type / credit_type / credit_amount และ payments.method = credit)

-- +goose Up
UPDATE customers SET tier = 'vip' WHERE tier = 'credit';
UPDATE tier_changes SET new_tier = 'vip' WHERE new_tier = 'credit';
ALTER TABLE customers DROP CONSTRAINT chk_customers_tier;
ALTER TABLE customers ADD CONSTRAINT chk_customers_tier CHECK (tier IN ('general', 'vip'));
ALTER TABLE tier_changes DROP CONSTRAINT chk_tier_changes_new_tier;
ALTER TABLE tier_changes ADD CONSTRAINT chk_tier_changes_new_tier CHECK (new_tier IN ('general', 'vip'));

-- +goose Down
-- คืนแค่ constraint ให้รับ credit ได้อีก ไม่ย้ายข้อมูลกลับ:
-- ตอน Up ลูกค้า credit กับ vip เดิมถูกรวมเป็น vip แล้ว ไม่มีข้อมูลบอกว่าใครเคยเป็น credit
ALTER TABLE customers DROP CONSTRAINT IF EXISTS chk_customers_tier;
ALTER TABLE customers ADD CONSTRAINT chk_customers_tier CHECK (tier IN ('general', 'vip', 'credit'));
ALTER TABLE tier_changes DROP CONSTRAINT IF EXISTS chk_tier_changes_new_tier;
ALTER TABLE tier_changes ADD CONSTRAINT chk_tier_changes_new_tier CHECK (new_tier IN ('general', 'vip', 'credit'));
