-- service_usages.request_id = รหัสคำขอที่ client สร้างตอนกดบันทึกการใช้ (กันกดซ้ำ/ส่งซ้ำแล้วตัดครั้งเกิน)
-- ว่างได้: แถวเก่าก่อนมีคอลัมน์นี้ไม่มีค่า · unique index ใน Postgres ยอมให้ NULL ซ้ำได้หลายแถว

-- +goose Up
ALTER TABLE service_usages ADD COLUMN request_id uuid;
CREATE UNIQUE INDEX uq_service_usages_request_id ON service_usages (request_id);

-- +goose Down
DROP INDEX IF EXISTS uq_service_usages_request_id;
ALTER TABLE service_usages DROP COLUMN IF EXISTS request_id;
