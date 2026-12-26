#!/usr/bin/env python3
# #54 วัดเวลา explain_orders.sql: แต่ละ query 6 รอบ ทิ้งรอบแรก (warm cache) ใช้ median ของ 5 รอบ
# ใช้: python3 scripts/perf/bench.py scripts/perf/explain_orders.sql  (รันจาก backend/)
# ผลแต่ละบรรทัด: กรณี ชนิด ms(median) buffers(shared hit+read) [Aggregate ที่ rows > 1000] จำนวนนับ(เฉพาะ Count)
import json,re,subprocess,statistics,sys
def psql(sql):
    r=subprocess.run(["docker","exec","-i","the-zins-db","psql","-U","postgres","-d","the_zins_db_perf","-tA","-v","ON_ERROR_STOP=1"],input=sql,capture_output=True,text=True)
    if r.returncode: sys.exit(r.stderr)
    return r.stdout.strip()
assert psql("SELECT current_database()")=="the_zins_db_perf"
s2=psql("SELECT id FROM branches WHERE code='S2'")
cu=psql("SELECT customer_id FROM orders GROUP BY customer_id ORDER BY count(*) DESC, customer_id LIMIT 1")
src=open(sys.argv[1]).read()
qs=re.findall(r"\\echo '--- (\w) (\S+)'\nEXPLAIN \(ANALYZE, BUFFERS\)\n(.*?);\n",src,re.S)
def walk(n):
    yield n
    for c in n.get("Plans",[]): yield from walk(c)
res={}
for k,kind,sql in qs:
    sql=sql.replace(":'s2'",f"'{s2}'").replace(":'cust'",f"'{cu}'")
    t=[];
    for i in range(6):
        o=json.loads(psql("EXPLAIN (ANALYZE, BUFFERS, FORMAT JSON) "+sql))[0]
        if i: t.append(o["Execution Time"]); p=o["Plan"]
    buf=p.get("Shared Hit Blocks",0)+p.get("Shared Read Blocks",0)
    aggs=[(n["Node Type"],n["Actual Rows"]) for n in walk(p) if "Aggregate" in n["Node Type"] and n["Actual Rows"]>1000]
    rows=psql(sql) if kind=="Count" else None
    print(k,kind,f"{statistics.median(t):.1f}",buf,aggs,rows)
