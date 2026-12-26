-- #61 วงเงินเครดิต VIP + อัพคอร์ส
-- วงเงิน 1 ก้อน = order_items 1 แถวที่ item_type = 'credit'
--   unit_price = ยอดตั้งต้น · credit_amount = วงเงิน · expires_at = วันหมดอายุ (ของเดิม)
--   deposit_min = มัดจำขั้นต่ำ (ยอดจ่ายรวมขั้นต่ำก่อนเริ่มใช้)
--   carry_over = มูลค่าที่ยกมาจากบิลคอร์สเดิมตอนอัพ · ไม่ใช่ payments เพราะเงินก้อนนี้จ่ายไปแล้วในบิลเดิม
--                (ถ้าใส่เป็น payments รายงานยอดขายจะนับซ้ำ) · ยอดบิล = qty × unit_price − discount − carry_over
--   upgraded_from_order_id = บิลคอร์สเดิมที่อัพมา · unique = อัพบิลเดิมได้ครั้งเดียว
--                            บิลเดิม "อัพแล้ว" = มีแถวชี้มา (ไม่เก็บสถานะซ้ำ) · ลบบิลใหม่ → บิลเดิมกลับมาใช้ได้เอง

-- +goose Up
ALTER TABLE order_items ADD COLUMN deposit_min numeric(12,2);
ALTER TABLE order_items ADD COLUMN carry_over numeric(12,2) NOT NULL DEFAULT 0;
ALTER TABLE order_items ADD COLUMN upgraded_from_order_id uuid;
ALTER TABLE order_items ADD CONSTRAINT fk_order_items_upgraded_from
    FOREIGN KEY (upgraded_from_order_id) REFERENCES orders (id);
CREATE UNIQUE INDEX uq_order_items_upgraded_from ON order_items (upgraded_from_order_id);
ALTER TABLE order_items ADD CONSTRAINT chk_order_items_carry_over CHECK (carry_over >= 0);
ALTER TABLE order_items ADD CONSTRAINT chk_order_items_deposit_min CHECK (deposit_min > 0);
-- ช่องวงเงินใช้ได้เฉพาะบรรทัด credit (กันกรอกผิดบรรทัด)
ALTER TABLE order_items ADD CONSTRAINT chk_order_items_credit_only CHECK (
    item_type = 'credit' OR (deposit_min IS NULL AND carry_over = 0 AND upgraded_from_order_id IS NULL)
);

-- คอร์สที่วงเงินก้อนนี้ใช้ได้ (ตกลงกันเป็นราย ๆ)
CREATE TABLE credit_allowed_courses (
    order_item_id uuid NOT NULL REFERENCES order_items (id) ON DELETE CASCADE,
    course_id uuid NOT NULL REFERENCES courses (id),
    PRIMARY KEY (order_item_id, course_id)
);

-- ประวัติการแก้เงื่อนไข: เก็บสาขาที่แก้ ไม่เก็บพนักงาน
CREATE TABLE credit_term_changes (
    id uuid DEFAULT gen_random_uuid() PRIMARY KEY,
    order_item_id uuid NOT NULL REFERENCES order_items (id) ON DELETE CASCADE,
    branch_id uuid NOT NULL REFERENCES branches (id),
    changed_at timestamp with time zone NOT NULL DEFAULT now(),
    old_deposit_min numeric(12,2) NOT NULL,
    new_deposit_min numeric(12,2) NOT NULL,
    old_package_price numeric(12,2) NOT NULL,
    new_package_price numeric(12,2) NOT NULL,
    old_credit_amount numeric(12,2) NOT NULL,
    new_credit_amount numeric(12,2) NOT NULL
);
CREATE INDEX idx_credit_term_changes_item ON credit_term_changes (order_item_id, changed_at);

-- +goose Down
DROP TABLE IF EXISTS credit_term_changes;
DROP TABLE IF EXISTS credit_allowed_courses;
ALTER TABLE order_items DROP CONSTRAINT IF EXISTS chk_order_items_credit_only;
ALTER TABLE order_items DROP CONSTRAINT IF EXISTS chk_order_items_deposit_min;
ALTER TABLE order_items DROP CONSTRAINT IF EXISTS chk_order_items_carry_over;
DROP INDEX IF EXISTS uq_order_items_upgraded_from;
ALTER TABLE order_items DROP CONSTRAINT IF EXISTS fk_order_items_upgraded_from;
ALTER TABLE order_items DROP COLUMN IF EXISTS upgraded_from_order_id;
ALTER TABLE order_items DROP COLUMN IF EXISTS carry_over;
ALTER TABLE order_items DROP COLUMN IF EXISTS deposit_min;
