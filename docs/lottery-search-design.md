# ระบบค้นหาสลาก

## 1. โจทย์

- สลาก ~**10,000,000 ใบ** แต่ละใบเป็น**เลข 6 หลัก** (`000000`–`999999`; เลขซ้ำกันได้เพราะเป็นคนละใบ ดังนั้นแต่ละใบมี `ticket_id` ของตัวเอง)
- ผู้ใช้ค้นด้วย **pattern 6 ตัวอักษร** ผสมระหว่างตัวเลขกับ wildcard `*` โดย `*` แทนเลขอะไรก็ได้ 1 ตัวในตำแหน่งนั้น เช่น `****23` (ลงท้าย 23), `1****5`, `123***`
- เมื่อผู้ใช้หลายคนค้น pattern เดียวกันพร้อมกัน ระบบต้องไม่แจกสลากใบเดียวกันให้มากกว่า 1 คน
- query ต้องเร็วแม้ข้อมูลเกิน 10 ล้าน+

## 2. สถาปัตยกรรมที่เลือก

DB - **PostgreSQL** 
โดยแตกเลขเป็นคอลัมน์รายตำแหน่ง + ให้ planner ทำ bitmap-AND index scan** สำหรับ wildcard matching และใช้ **`FOR UPDATE SKIP LOCKED`** สำหรับการจัดสรรที่ไม่ซ้ำภายใต้ concurrency พร้อม **reservation TTL** รองรับ flow จอง-แล้ว-ค่อยจ่าย และ**อาจเสริม Redis** เป็นตัวเร่งการจัดสรร

## 3. โครงสร้างข้อมูล

```sql
CREATE TABLE tickets (
    ticket_id    BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    number       CHAR(6)  NOT NULL,         
    d1 SMALLINT NOT NULL, d2 SMALLINT NOT NULL, d3 SMALLINT NOT NULL,
    d4 SMALLINT NOT NULL, d5 SMALLINT NOT NULL, d6 SMALLINT NOT NULL,
    status       SMALLINT NOT NULL DEFAULT 0,        -- 0=ว่าง, 1=จองอยู่, 2=ขายแล้ว
    reserved_by  BIGINT,
    reserved_until TIMESTAMPTZ
);

-- btree หนึ่งตัวต่อหนึ่งตำแหน่ง เป็น partial index เฉพาะใบที่ยังว่าง
CREATE INDEX idx_d1 ON tickets (d1) WHERE status = 0;
-- ... idx_d2 .. idx_d6 เหมือนกัน
CREATE INDEX idx_number_avail ON tickets (number) WHERE status = 0;  -- ค้นแบบตรงตัว / prefix
CREATE INDEX idx_reserved_until ON tickets (reserved_until) WHERE status = 1;  -- ใช้กวาดใบที่หมดเวลาจอง
```

## 4. การค้นหา wildcard

pattern หนึ่งอันคือ *เงื่อนไข equality รายตำแหน่งที่ AND กัน* เช่น `1**4*5` แปลว่า `d1=1 AND d4=4 AND d6=5`

```sql
SELECT ticket_id, number
FROM tickets
WHERE d1 = 1 AND d4 = 4 AND d6 = 5 AND status = 0
```

Planner จะเอา partial index ที่เกี่ยวข้องมา **bitmap-AND** กัน — index ของแต่ละหลักมี selectivity 1/10 ดังนั้นถ้าระบุเลขแน่นอน *k* ตัว จำนวน candidate จะเหลือ `10M / 10^k` แถวก่อนแตะ heap (เช่น `**23**` เหลือ ~100,000 แถว, `1234**` เหลือ ~100 แถว) กรณีพิเศษ:

- **pattern แบบ prefix** (`123***`) ใช้ `idx_number_avail` ตรง ๆ ได้เลย (`number BETWEEN '123000' AND '123999'`) เป็น range scan ธรรมดา เร็วที่สุด
- **`******`** (wildcard ล้วน) ข้ามการค้นหาไปเลย หยิบจากกองที่ว่างด้วย `LIMIT 1`
- pattern ที่ระบุเลขแค่หลักเดียว (~1 ล้าน candidate) ก็ยังถูก เพราะ query **ไม่เคย materialise** ผลลัพธ์ทั้งชุด — การจัดสรรต้องการแค่ **1 ใบ** (`LIMIT 1`) การ scan จึงหยุดแทบจะทันที


## 5. การจัดสรรที่ไม่ซ้ำ

```sql
BEGIN;
WITH candidate AS (
    SELECT ticket_id
    FROM tickets
    WHERE d1 = 1 AND d4 = 4 AND d6 = 5     
      AND status = 0
    LIMIT 1
    FOR UPDATE SKIP LOCKED                  
)
UPDATE tickets t
SET    status = 1,
       reserved_by = :user_id,
       reserved_until = now() + interval '5 minutes'
FROM   candidate
WHERE  t.ticket_id = candidate.ticket_id
RETURNING t.ticket_id, t.number;
COMMIT;
```