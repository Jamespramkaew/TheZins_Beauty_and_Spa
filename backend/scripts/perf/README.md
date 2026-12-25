# perf: GET /api/orders (#54)

วัดเวลา `repository.List` ของบิลบนข้อมูลประมาณ 110,000 บิล
ทุกคำสั่งชี้ไปที่ `the_zins_db_perf` เท่านั้น ห้ามรันกับ `the_zins_db` (dev) หรือ `the_zins_db_test`

รันจากโฟลเดอร์ `backend/`

## 1. เตรียม DB

```sh
docker exec the-zins-db createdb -U postgres the_zins_db_perf
DB_NAME=the_zins_db_perf go run ./cmd/migrate up
DB_NAME=the_zins_db_perf go run cmd/seed/main.go   # ห้ามใช้ -reset และ make seed-reset
```

ใช้ `DB_NAME=...` นำหน้าได้ เพราะ config อ่าน env ก่อน `.env` (godotenv ไม่ทับค่าที่ตั้งไว้แล้ว)

## 2. ใส่บิลจำนวนมาก

```sh
docker exec -i the-zins-db psql -U postgres -d the_zins_db_perf < scripts/perf/seed_orders.sql
```

ข้อมูลที่ได้: ลูกค้า `PERF-` 5,000 คน · 3 สาขา × 20 บิล/วัน × 1,826 วัน · บิลละ 1–4 รายการ
และการจ่ายแบบจ่ายครบ 80% / จ่ายบางส่วน 10% / ไม่จ่าย 10%

สคริปต์จะหยุดเองถ้า `current_database()` ไม่ใช่ `the_zins_db_perf` หรือเคยใส่ข้อมูลไปแล้ว

## 3. EXPLAIN

```sh
docker exec -i the-zins-db psql -U postgres -d the_zins_db_perf < scripts/perf/explain_orders.sql
```

มีทั้ง Count และดึงแถว ครบ 4 กรณี (A–D) SQL ในไฟล์คัดมาจากที่ GORM ส่งจริง (หลังแก้ #54 รอบ 2)
ถ้าแก้ `repository.List` ต้องดึง SQL ใหม่มาแทน

## 4. วัดเวลา

```sh
python3 scripts/perf/bench.py scripts/perf/explain_orders.sql
```

รันทุก query ใน `explain_orders.sql` คนละ 6 รอบ ทิ้งรอบแรก (warm cache) แล้วใช้ median ของ 5 รอบที่เหลือ
แต่ละบรรทัดพิมพ์ กรณี · ชนิด · ms · buffers (shared hit+read) · Aggregate ที่ rows > 1000 · จำนวนที่นับได้

ผลบนเครื่องผู้วัด (ดึงแถว ms) ก่อน → หลังแก้: A 210.5 → 0.6 · B 198.4 → 122.3 · C 173.7 → 0.7 · D 245.5 → 244.9

## 5. ลบ DB เมื่อเสร็จ

```sh
docker exec the-zins-db dropdb -U postgres the_zins_db_perf
```
