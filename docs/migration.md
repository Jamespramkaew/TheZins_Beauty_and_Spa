# Database migration (goose)

ตารางในฐานข้อมูลสร้างจากไฟล์ SQL ใน `backend/database/migrations/` โดยใช้ [goose](https://github.com/pressly/goose) v3.30.2
goose จดไว้ในตาราง `goose_db_version` ว่ารันไฟล์ไหนไปแล้ว จึงรู้ว่าฐานข้อมูลอยู่ version ไหน และย้อนกลับได้

ไฟล์ migration ถูกฝังเข้าโปรแกรมตอน build (`go:embed`) ตอนเปิด server (`make run`) และตอน `make seed` จะรันไฟล์ที่ยังไม่ได้รันให้เองอัตโนมัติ

> เลิกใช้ AutoMigrate + `extra.sql` แล้ว `internal/models/extra.sql` ยังเก็บไว้เป็นประวัติ แต่โปรแกรมไม่ได้รันไฟล์นั้นอีก

## คำสั่ง (รันในโฟลเดอร์ `backend`)

| คำสั่ง | ทำอะไร |
|---|---|
| `make migrate-up` | รันทุกไฟล์ที่ยังไม่ได้รัน (ไฟล์ที่รันแล้วข้ามไป รันซ้ำได้) |
| `make migrate-down` | ย้อนไฟล์ล่าสุด 1 ไฟล์ (รันส่วน `-- +goose Down` ของไฟล์นั้น) |
| `make migrate-status` | แสดงทุกไฟล์ว่า `applied` (รันแล้ว) หรือ `pending` (ยังไม่รัน) |
| `make migrate-new name=add_xxx` | สร้างไฟล์ใหม่เลขถัดไป เช่น `00002_add_xxx.sql` |

ทุกคำสั่งใช้ฐานข้อมูลตาม `.env` (เหมือน `make run`)
`make seed-reset` = ย้อนทุกไฟล์ (ตารางหายหมด) → รันใหม่ทุกไฟล์ → ใส่ข้อมูลตัวอย่าง

## เปลี่ยนตาราง ทำยังไง

ตัวอย่าง: เพิ่มคอลัมน์ `note` ให้ `rooms`

1. แก้ struct ใน `internal/models` (เพิ่ม field `Note`)
2. `make migrate-new name=add_rooms_note` แล้วเขียนไฟล์ที่ได้:

   ```sql
   -- +goose Up
   ALTER TABLE rooms ADD COLUMN note text;

   -- +goose Down
   ALTER TABLE rooms DROP COLUMN note;
   ```

3. `make migrate-up` → `make migrate-down` → `make migrate-up` ต้องไม่ error (เช็กว่า Down ย้อนได้จริง)
4. `make test-integration-isolated` ต้องผ่าน
5. commit struct กับไฟล์ migration ใน PR เดียวกัน

เขียน SQL ที่มี `;` อยู่ข้างใน (เช่น `DO $$ ... $$` หรือ function) ต้องครอบด้วย

```sql
-- +goose StatementBegin
DO $$ BEGIN ... END $$;
-- +goose StatementEnd
```

## กฎของทีม

1. **แก้ตาราง = แก้ struct + สร้างไฟล์ migration ใหม่คู่กันทุกครั้ง** ไม่มีไฟล์ migration = ฐานข้อมูลไม่เปลี่ยน (ไม่มี AutoMigrate แล้ว)
2. **ห้ามแก้ไฟล์ที่ merge แล้ว** เครื่องอื่นรันไฟล์นั้นไปแล้ว goose จะไม่รันซ้ำ ที่แก้จะไม่มีผล ให้สร้างไฟล์ใหม่แทน (รวมถึงแก้ของไฟล์เก่าที่ผิด)
3. **เลขไฟล์ชนกัน** (สอง PR สร้าง `00002_...` พร้อมกัน) ให้คนที่ merge ทีหลังเปลี่ยนเลขของตัวเองเป็นเลขถัดไป แล้วรัน `make migrate-up` / test ใหม่ก่อน merge

## ฐานข้อมูลที่มีอยู่แล้ว (สร้างจาก AutoMigrate เดิม)

ฐานข้อมูลแบบเก่ามีตารางแล้ว แต่ไม่มี `goose_db_version` ถ้ารัน `make migrate-up` (หรือ `make run`) เลย จะ error `relation "..." already exists`

### ทาง A: เครื่อง dev (ข้อมูลทิ้งได้)

ลบฐานข้อมูลแล้วสร้างใหม่ด้วย goose:

```bash
docker exec the-zins-db psql -U postgres -c "DROP DATABASE the_zins_db"
docker exec the-zins-db psql -U postgres -c "CREATE DATABASE the_zins_db"
cd backend
make migrate-up
make seed
```

(ชื่อ container / ฐานข้อมูลตาม `.env` ของเครื่องตัวเอง)
ฐานข้อมูลทดสอบ `the_zins_db_test` ก็ทำแบบเดียวกัน หรือ `DROP DATABASE the_zins_db_test` แล้ว `make test-integration-isolated` จะสร้างใหม่ให้

### ทาง B: วันขึ้นเครื่องจริง (ข้อมูลต้องอยู่)

ตารางบนเครื่องจริงตรงกับไฟล์ `00001_init.sql` อยู่แล้ว แค่บอก goose ว่าไฟล์ 1 รันแล้ว โดยไม่แตะข้อมูล:

1. backup ฐานข้อมูลก่อน (`pg_dump`)
2. `make migrate-status` → goose สร้างตาราง `goose_db_version` ให้ และต้องเห็น `00001_init.sql pending`
3. บอกว่าไฟล์ 1 รันแล้ว:

   ```sql
   INSERT INTO goose_db_version (version_id, is_applied) VALUES (1, true);
   ```

4. `make migrate-status` ต้องเห็น `00001_init.sql applied`
5. `make migrate-up` ต้องไม่ error และข้อมูลเดิมยังอยู่ครบ

ห้ามรัน `make migrate-down` หรือ `make seed-reset` บนเครื่องจริง: ไฟล์ 1 ย้อนกลับ = ลบทุกตาราง
