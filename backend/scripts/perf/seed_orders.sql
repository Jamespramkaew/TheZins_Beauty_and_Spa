-- #54 ข้อมูลบิลจำนวนมากสำหรับวัดเวลา GET /api/orders
-- รันบน the_zins_db_perf เท่านั้น (หลัง migrate + seed) ดู README.md
-- ใช้ setseed + เรียงด้วยคอลัมน์ที่ไม่สุ่ม รันบน DB ใหม่ได้ข้อมูลเหมือนเดิมทุกครั้ง
\set ON_ERROR_STOP on

-- กันรันผิด DB: ต้องเป็น the_zins_db_perf และยังไม่เคยใส่ข้อมูล PERF-
SELECT current_database() = 'the_zins_db_perf' AS ok_db,
       NOT EXISTS (SELECT 1 FROM customers WHERE hn_no LIKE 'PERF-%') AS ok_fresh \gset
\if :ok_db
\else
  \echo 'หยุด: current_database() ไม่ใช่ the_zins_db_perf'
  \quit
\endif
\if :ok_fresh
\else
  \echo 'หยุด: มีข้อมูล PERF- แล้ว ให้ dropdb แล้วเริ่มใหม่ตาม README'
  \quit
\endif

BEGIN;
SELECT setseed(0.54);

-- ลูกค้า 5,000 คน hn_no = PERF-000001 .. PERF-005000
INSERT INTO customers (fname, lname, hn_no, created_at)
SELECT 'Perf' || g, 'Customer', 'PERF-' || lpad(g::text, 6, '0'), now()
FROM generate_series(1, 5000) g;

CREATE TEMP TABLE pc AS
  SELECT id, row_number() OVER (ORDER BY hn_no) rn FROM customers WHERE hn_no LIKE 'PERF-%';
CREATE TEMP TABLE pb AS
  SELECT id, code FROM branches;
CREATE TEMP TABLE pcourse AS
  SELECT id, max_session, row_number() OVER (ORDER BY name, id) - 1 rn FROM courses WHERE deleted_at IS NULL;
CREATE TEMP TABLE pstock AS
  SELECT id, row_number() OVER (ORDER BY name, id) - 1 rn FROM stocks WHERE deleted_at IS NULL;

-- 3 สาขา × 20 บิล/วัน × 1,826 วันย้อนหลังจากวันนี้
-- สุ่มตามลำดับ (code, d, n) ที่ตายตัว ค่าสุ่มจึงตกที่บิลเดิมทุกครั้ง
CREATE TEMP TABLE po AS
SELECT s.*,
       (1 + floor(random() * 5000))::int crn,
       (1 + floor(random() * 4))::int    nitems,
       random()                          pay_r
FROM (SELECT gen_random_uuid() id, b.id branch_id, b.code, (current_date - d) order_date, n
      FROM pb b, generate_series(1, 1826) d, generate_series(1, 20) n
      ORDER BY b.code, d, n) s;

INSERT INTO orders (id, order_no, customer_id, branch_id, source, order_date, created_at)
SELECT po.id,
       'P' || po.code || '-' || to_char(po.order_date, 'YYYYMMDD') || '-' || lpad(po.n::text, 3, '0'),
       pc.id, po.branch_id, 'walk-in', po.order_date,
       po.order_date + time '10:00' + make_interval(mins => po.n * 15)
FROM po JOIN pc ON pc.rn = po.crn;

-- บิลละ 1–4 รายการ ครึ่งหนึ่งเป็นคอร์ส (course_id + total_session) อีกครึ่งเป็นสินค้า (stock_id)
CREATE TEMP TABLE pi AS
SELECT x.*, random() r_type, random() r_pick, (1 + floor(random() * 2))::int qty,
       (500 + floor(random() * 96) * 100)::numeric(12,2) unit_price
FROM (SELECT po.id order_id, l line_no
      FROM po, generate_series(1, 4) l
      WHERE l <= po.nitems
      ORDER BY po.code, po.order_date DESC, po.n, l) x;

INSERT INTO order_items (order_id, line_no, item_type, course_id, stock_id, qty, unit_price, discount, total_session)
SELECT pi.order_id, pi.line_no,
       CASE WHEN pi.r_type < 0.5 THEN 'course' ELSE 'stock' END,
       c.id, s.id, pi.qty, pi.unit_price, 0,
       CASE WHEN pi.r_type < 0.5 THEN c.max_session * pi.qty END
FROM pi
LEFT JOIN pcourse c ON pi.r_type < 0.5
     AND c.rn = floor(pi.r_pick * (SELECT count(*) FROM pcourse))::int
LEFT JOIN pstock s ON pi.r_type >= 0.5
     AND s.rn = floor(pi.r_pick * (SELECT count(*) FROM pstock))::int;

CREATE TEMP TABLE tot AS
  SELECT order_id, SUM(qty * unit_price) total FROM pi GROUP BY order_id;

-- จ่ายครบ 80% (2 งวด) · บางส่วน 10% (ครึ่งเดียว) · ไม่จ่าย 10%   ยอดต่ำสุด 500 จึง amount > 0 เสมอ
INSERT INTO payments (order_id, paid_at, amount, method)
SELECT po.id, po.order_date + time '11:00', round(t.total / 2, 2), 'cash'
FROM po JOIN tot t ON t.order_id = po.id WHERE po.pay_r < 0.9;
INSERT INTO payments (order_id, paid_at, amount, method)
SELECT po.id, po.order_date + time '12:00', t.total - round(t.total / 2, 2), 'transfer'
FROM po JOIN tot t ON t.order_id = po.id WHERE po.pay_r < 0.8;

COMMIT;
ANALYZE;

SELECT (SELECT count(*) FROM orders)      AS orders,
       (SELECT count(*) FROM order_items) AS order_items,
       (SELECT count(*) FROM payments)    AS payments;
