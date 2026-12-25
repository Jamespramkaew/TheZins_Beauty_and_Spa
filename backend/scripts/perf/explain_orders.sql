-- #54 EXPLAIN ของ repository.List (internal/order) หลังแก้ให้กรองก่อนรวมยอด
-- SQL ข้างล่างดึงจาก GORM จริง (ดัก logger ตอนเรียก List) แทน uuid ด้วยตัวแปร psql เท่านั้น
-- รันบน the_zins_db_perf หลัง seed_orders.sql ดู README.md
\set ON_ERROR_STOP on
SELECT current_database() = 'the_zins_db_perf' AS ok_db \gset
\if :ok_db
\else
  \echo 'หยุด: current_database() ไม่ใช่ the_zins_db_perf'
  \quit
\endif

SELECT id AS s2 FROM branches WHERE code = 'S2' \gset
-- ลูกค้าที่มีบิลมากที่สุด เสมอกันเลือก customer_id น้อยสุด จึงได้คนเดิมทุกครั้ง
SELECT customer_id AS cust FROM orders GROUP BY customer_id ORDER BY count(*) DESC, customer_id LIMIT 1 \gset

\echo '=== A: branch = S2 · page 1 · page_size 20'
\echo '--- A Count'
EXPLAIN (ANALYZE, BUFFERS)
SELECT count(*) FROM orders AS o JOIN branches AS b ON b.id = o.branch_id JOIN customers AS c ON c.id = o.customer_id WHERE o.branch_id = :'s2' AND EXISTS (SELECT 1 FROM order_items i WHERE i.order_id = o.id);

\echo '--- A ดึงแถว'
EXPLAIN (ANALYZE, BUFFERS)
SELECT o.*, b.code AS branch_code, c.hn_no AS customer_hn_no, TRIM(CONCAT(c.fname, ' ', c.lname)) AS customer_name, t.total, COALESCE(p.paid, 0) AS paid FROM (SELECT o.* FROM orders AS o WHERE o.branch_id = :'s2' AND EXISTS (SELECT 1 FROM order_items i WHERE i.order_id = o.id) ORDER BY o.order_date DESC, o.order_no DESC LIMIT 20) AS o JOIN branches AS b ON b.id = o.branch_id JOIN customers AS c ON c.id = o.customer_id JOIN LATERAL (SELECT SUM(qty * unit_price - discount) AS total FROM order_items WHERE order_id = o.id) AS t ON true LEFT JOIN LATERAL (SELECT SUM(amount) AS paid FROM payments WHERE order_id = o.id) AS p ON true ORDER BY o.order_date DESC, o.order_no DESC;

\echo '=== B: branch = S2 · status = partial'
\echo '--- B Count'
EXPLAIN (ANALYZE, BUFFERS)
SELECT count(*) FROM orders AS o JOIN branches AS b ON b.id = o.branch_id JOIN customers AS c ON c.id = o.customer_id JOIN (SELECT order_id, SUM(qty * unit_price - discount) AS total FROM "order_items" WHERE order_id IN (SELECT o.id FROM orders AS o WHERE o.branch_id = :'s2') GROUP BY "order_id") AS t ON t.order_id = o.id LEFT JOIN (SELECT order_id, SUM(amount) AS paid FROM "payments" WHERE order_id IN (SELECT o.id FROM orders AS o WHERE o.branch_id = :'s2') GROUP BY "order_id") AS p ON p.order_id = o.id WHERE o.branch_id = :'s2' AND (COALESCE(p.paid, 0) > 0 AND COALESCE(p.paid, 0) < t.total);

\echo '--- B ดึงแถว'
EXPLAIN (ANALYZE, BUFFERS)
SELECT o.*, b.code AS branch_code, c.hn_no AS customer_hn_no, TRIM(CONCAT(c.fname, ' ', c.lname)) AS customer_name, t.total, COALESCE(p.paid, 0) AS paid FROM orders AS o JOIN branches AS b ON b.id = o.branch_id JOIN customers AS c ON c.id = o.customer_id JOIN (SELECT order_id, SUM(qty * unit_price - discount) AS total FROM "order_items" WHERE order_id IN (SELECT o.id FROM orders AS o WHERE o.branch_id = :'s2') GROUP BY "order_id") AS t ON t.order_id = o.id LEFT JOIN (SELECT order_id, SUM(amount) AS paid FROM "payments" WHERE order_id IN (SELECT o.id FROM orders AS o WHERE o.branch_id = :'s2') GROUP BY "order_id") AS p ON p.order_id = o.id WHERE o.branch_id = :'s2' AND (COALESCE(p.paid, 0) > 0 AND COALESCE(p.paid, 0) < t.total) ORDER BY o.order_date DESC, o.order_no DESC LIMIT 20;

\echo '=== C: customer_id = ลูกค้าที่มีบิลมากที่สุด'
\echo '--- C Count'
EXPLAIN (ANALYZE, BUFFERS)
SELECT count(*) FROM orders AS o JOIN branches AS b ON b.id = o.branch_id JOIN customers AS c ON c.id = o.customer_id WHERE o.customer_id = :'cust' AND EXISTS (SELECT 1 FROM order_items i WHERE i.order_id = o.id);

\echo '--- C ดึงแถว'
EXPLAIN (ANALYZE, BUFFERS)
SELECT o.*, b.code AS branch_code, c.hn_no AS customer_hn_no, TRIM(CONCAT(c.fname, ' ', c.lname)) AS customer_name, t.total, COALESCE(p.paid, 0) AS paid FROM (SELECT o.* FROM orders AS o WHERE o.customer_id = :'cust' AND EXISTS (SELECT 1 FROM order_items i WHERE i.order_id = o.id) ORDER BY o.order_date DESC, o.order_no DESC LIMIT 20) AS o JOIN branches AS b ON b.id = o.branch_id JOIN customers AS c ON c.id = o.customer_id JOIN LATERAL (SELECT SUM(qty * unit_price - discount) AS total FROM order_items WHERE order_id = o.id) AS t ON true LEFT JOIN LATERAL (SELECT SUM(amount) AS paid FROM payments WHERE order_id = o.id) AS p ON true ORDER BY o.order_date DESC, o.order_no DESC;

\echo '=== D: ไม่มี branch · status = partial (query แบบเดิม)'
\echo '--- D Count'
EXPLAIN (ANALYZE, BUFFERS)
SELECT count(*) FROM orders AS o JOIN branches AS b ON b.id = o.branch_id JOIN customers AS c ON c.id = o.customer_id JOIN (SELECT order_id, SUM(qty * unit_price - discount) AS total FROM "order_items" GROUP BY "order_id") AS t ON t.order_id = o.id LEFT JOIN (SELECT order_id, SUM(amount) AS paid FROM "payments" GROUP BY "order_id") AS p ON p.order_id = o.id WHERE COALESCE(p.paid, 0) > 0 AND COALESCE(p.paid, 0) < t.total;

\echo '--- D ดึงแถว'
EXPLAIN (ANALYZE, BUFFERS)
SELECT o.*, b.code AS branch_code, c.hn_no AS customer_hn_no, TRIM(CONCAT(c.fname, ' ', c.lname)) AS customer_name, t.total, COALESCE(p.paid, 0) AS paid FROM orders AS o JOIN branches AS b ON b.id = o.branch_id JOIN customers AS c ON c.id = o.customer_id JOIN (SELECT order_id, SUM(qty * unit_price - discount) AS total FROM "order_items" GROUP BY "order_id") AS t ON t.order_id = o.id LEFT JOIN (SELECT order_id, SUM(amount) AS paid FROM "payments" GROUP BY "order_id") AS p ON p.order_id = o.id WHERE COALESCE(p.paid, 0) > 0 AND COALESCE(p.paid, 0) < t.total ORDER BY o.order_date DESC, o.order_no DESC LIMIT 20;

