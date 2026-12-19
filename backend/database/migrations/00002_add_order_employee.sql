-- orders.employee_id = พนักงานเปิดบิล (เดิมค่านี้ไปลงแค่ stock_logs บิลที่มีแต่คอร์สจึงไม่ได้เก็บ)
-- ว่างได้: บิลเก่าก่อนมีคอลัมน์นี้ไม่มีค่า (ไม่กรอกย้อนหลัง)

-- +goose Up
ALTER TABLE orders ADD COLUMN employee_id uuid;
ALTER TABLE orders ADD CONSTRAINT fk_orders_employee FOREIGN KEY (employee_id) REFERENCES employees(id);
CREATE INDEX idx_orders_employee_id ON orders (employee_id);

-- +goose Down
DROP INDEX IF EXISTS idx_orders_employee_id;
ALTER TABLE orders DROP CONSTRAINT IF EXISTS fk_orders_employee;
ALTER TABLE orders DROP COLUMN IF EXISTS employee_id;
