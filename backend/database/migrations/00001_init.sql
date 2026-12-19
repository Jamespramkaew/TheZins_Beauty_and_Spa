-- Baseline: schema ที่ AutoMigrate + extra.sql เคยสร้าง (สถานะ ณ วันเปลี่ยนมาใช้ goose)
-- ได้จาก pg_dump --schema-only --no-owner --no-privileges ของ the_zins_db_test (PostgreSQL 17)
-- แล้วตัดบรรทัด SET / SELECT pg_catalog / \restrict / COMMENT ON EXTENSION และคอมเมนต์ของ pg_dump ออก
-- CHECK แบบรายการค่าเขียนเป็น col IN (...) (แบบที่ AutoMigrate ส่ง) ไม่ใช่ = ANY (ARRAY[...]) ที่ pg_dump พิมพ์
-- เพื่อให้ Postgres เก็บข้อความ constraint ตรงกับ DB ที่สร้างด้วย AutoMigrate (pg_dump สองแบบ diff แล้วไม่ต่าง)
-- ไฟล์นี้ merge แล้วห้ามแก้ ถ้าจะเปลี่ยนตาราง ให้สร้างไฟล์ migration ใหม่ (ดู docs/migration.md)

-- +goose Up
CREATE EXTENSION IF NOT EXISTS btree_gist WITH SCHEMA public;

CREATE TABLE public.appointment_staff (
    appointment_id uuid NOT NULL,
    employee_id uuid NOT NULL
);

CREATE TABLE public.appointments (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    room_id uuid NOT NULL,
    customer_id uuid NOT NULL,
    start_at timestamp with time zone NOT NULL,
    end_at timestamp with time zone NOT NULL,
    status character varying(10) DEFAULT 'booked'::character varying NOT NULL,
    note text,
    created_at timestamp with time zone,
    CONSTRAINT chk_appointments_end_at CHECK ((end_at > start_at)),
    CONSTRAINT chk_appointments_status CHECK (status IN ('booked', 'done', 'cancelled', 'no-show'))
);

CREATE TABLE public.branches (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    code character varying(10) NOT NULL,
    name character varying(100) NOT NULL,
    is_active boolean DEFAULT true NOT NULL
);

CREATE TABLE public.commission_payouts (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    employee_id uuid NOT NULL,
    period_start date NOT NULL,
    period_end date NOT NULL,
    course_sale_comm numeric(12,2) NOT NULL,
    product_sale_comm numeric(12,2) NOT NULL,
    service_comm numeric(12,2) NOT NULL,
    total numeric(12,2) NOT NULL,
    paid_at timestamp with time zone,
    note text
);

CREATE TABLE public.commission_rates (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    type character varying(20) NOT NULL,
    min_amount numeric(12,2) NOT NULL,
    max_amount numeric(12,2),
    rate numeric(5,2) NOT NULL,
    CONSTRAINT chk_commission_rates_type CHECK (type IN ('course_sale', 'product_sale'))
);

CREATE TABLE public.course_items (
    course_id uuid NOT NULL,
    stock_id uuid NOT NULL,
    use_qty bigint NOT NULL,
    CONSTRAINT chk_course_items_use_qty CHECK ((use_qty > 0))
);

CREATE TABLE public.courses (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    name character varying(150) NOT NULL,
    price numeric(12,2) NOT NULL,
    max_session bigint NOT NULL,
    valid_day bigint,
    service_comm numeric(12,2) DEFAULT '0'::numeric NOT NULL,
    category character varying(50),
    is_active boolean DEFAULT true NOT NULL,
    created_at timestamp with time zone,
    deleted_at timestamp with time zone,
    CONSTRAINT chk_courses_max_session CHECK ((max_session >= 1)),
    CONSTRAINT chk_courses_price CHECK ((price >= (0)::numeric))
);

CREATE TABLE public.customers (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    fname character varying(100) NOT NULL,
    lname character varying(100),
    nickname character varying(50) DEFAULT ''::character varying NOT NULL,
    address text,
    citizen_id character varying(13),
    tier character varying(10) DEFAULT 'general'::character varying NOT NULL,
    hn_no character varying(20) NOT NULL,
    tel character varying(20),
    b_day date,
    chronic_disease text DEFAULT ''::text NOT NULL,
    note text DEFAULT ''::text NOT NULL,
    created_at timestamp with time zone,
    CONSTRAINT chk_customers_tier CHECK (tier IN ('general', 'vip', 'credit'))
);

CREATE TABLE public.employees (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    name character varying(100) NOT NULL,
    role character varying(10) NOT NULL,
    branch_id uuid NOT NULL,
    is_active boolean DEFAULT true NOT NULL,
    created_at timestamp with time zone,
    CONSTRAINT chk_employees_role CHECK (role IN ('consult', 'manager', 'TP'))
);

CREATE TABLE public.order_item_sellers (
    order_item_id uuid NOT NULL,
    employee_id uuid NOT NULL,
    share_percent numeric(5,2),
    commission numeric(12,2) NOT NULL,
    payout_id uuid
);

CREATE TABLE public.order_items (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    order_id uuid NOT NULL,
    line_no bigint NOT NULL,
    item_type character varying(10) NOT NULL,
    course_id uuid,
    stock_id uuid,
    qty bigint DEFAULT 1 NOT NULL,
    unit_price numeric(12,2) NOT NULL,
    discount numeric(12,2) DEFAULT '0'::numeric NOT NULL,
    total_session bigint,
    credit_type character varying(10),
    credit_amount numeric(12,2),
    expires_at date,
    CONSTRAINT chk_order_items_credit_type CHECK (credit_type IN ('course', 'product')),
    CONSTRAINT chk_order_items_item_type CHECK (item_type IN ('course', 'stock', 'credit')),
    CONSTRAINT chk_order_items_line_no CHECK ((line_no >= 1)),
    CONSTRAINT chk_order_items_qty CHECK ((qty >= 1)),
    CONSTRAINT chk_order_items_type CHECK (((((item_type)::text = 'course'::text) AND (course_id IS NOT NULL)) OR (((item_type)::text = 'stock'::text) AND (stock_id IS NOT NULL)) OR (((item_type)::text = 'credit'::text) AND (credit_type IS NOT NULL) AND (credit_amount IS NOT NULL))))
);

CREATE TABLE public.orders (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    order_no character varying(30) NOT NULL,
    customer_id uuid NOT NULL,
    branch_id uuid NOT NULL,
    source character varying(10),
    order_date date NOT NULL,
    created_at timestamp with time zone,
    CONSTRAINT chk_orders_source CHECK (source IN ('phone', 'walk-in', 'page'))
);

CREATE TABLE public.payments (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    order_id uuid NOT NULL,
    paid_at timestamp with time zone NOT NULL,
    amount numeric(12,2) NOT NULL,
    method character varying(10) NOT NULL,
    reference character varying(100),
    CONSTRAINT chk_payments_amount CHECK ((amount > (0)::numeric)),
    CONSTRAINT chk_payments_method CHECK (method IN ('cash', 'transfer', 'card', 'credit'))
);

CREATE TABLE public.rooms (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    branch_id uuid NOT NULL,
    room_name character varying(50) NOT NULL,
    is_active boolean DEFAULT true NOT NULL
);

CREATE TABLE public.service_usages (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    order_item_id uuid NOT NULL,
    course_id uuid,
    price_charged numeric(12,2),
    branch_id uuid NOT NULL,
    used_at timestamp with time zone NOT NULL,
    note text
);

CREATE TABLE public.stock_containers (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    stock_id uuid NOT NULL,
    branch_id uuid NOT NULL,
    opened_at timestamp with time zone NOT NULL,
    closed_at timestamp with time zone,
    close_reason character varying(10),
    uses_count bigint,
    CONSTRAINT chk_stock_containers_close_reason CHECK (close_reason IN ('finished', 'damaged', 'expired')),
    CONSTRAINT chk_stock_containers_closed_at CHECK ((((closed_at IS NULL) = (close_reason IS NULL)) AND ((closed_at IS NULL) = (uses_count IS NULL))))
);

CREATE TABLE public.stock_logs (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    stock_id uuid NOT NULL,
    branch_id uuid NOT NULL,
    qty_change bigint NOT NULL,
    log_type character varying(20) NOT NULL,
    order_item_id uuid,
    usage_id uuid,
    note text,
    employee_id uuid NOT NULL,
    created_at timestamp with time zone,
    CONSTRAINT chk_stock_logs_log_type CHECK (log_type IN ('receive', 'sale', 'use', 'open', 'damaged', 'expired', 'internal', 'transfer', 'adjust', 'count_diff'))
);

CREATE TABLE public.stocks (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    name character varying(150) NOT NULL,
    price numeric(12,2) DEFAULT '0'::numeric NOT NULL,
    is_sellable boolean NOT NULL,
    category character varying(10) NOT NULL,
    uses_per_unit bigint DEFAULT 1 NOT NULL,
    min_qty bigint DEFAULT 0 NOT NULL,
    is_active boolean DEFAULT true NOT NULL,
    created_at timestamp with time zone,
    deleted_at timestamp with time zone,
    CONSTRAINT chk_stocks_category CHECK (category IN ('premium', 'normal')),
    CONSTRAINT chk_stocks_uses_per_unit CHECK ((uses_per_unit >= 1))
);

CREATE TABLE public.tier_changes (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    customer_id uuid NOT NULL,
    new_tier character varying(10) NOT NULL,
    changed_by uuid NOT NULL,
    changed_at timestamp with time zone NOT NULL,
    CONSTRAINT chk_tier_changes_new_tier CHECK (new_tier IN ('general', 'vip', 'credit'))
);

CREATE TABLE public.usage_staff (
    usage_id uuid NOT NULL,
    employee_id uuid NOT NULL,
    commission numeric(12,2) NOT NULL,
    payout_id uuid
);

CREATE TABLE public.users (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    username character varying(50) NOT NULL,
    password character varying(255) NOT NULL,
    branch_id uuid,
    role character varying(10) NOT NULL,
    CONSTRAINT chk_users_role CHECK (role IN ('branch', 'admin')),
    CONSTRAINT chk_users_role_branch CHECK (((((role)::text = 'admin'::text) AND (branch_id IS NULL)) OR (((role)::text = 'branch'::text) AND (branch_id IS NOT NULL))))
);

ALTER TABLE ONLY public.appointment_staff
    ADD CONSTRAINT appointment_staff_pkey PRIMARY KEY (appointment_id, employee_id);

ALTER TABLE ONLY public.appointments
    ADD CONSTRAINT appointments_pkey PRIMARY KEY (id);

ALTER TABLE ONLY public.branches
    ADD CONSTRAINT branches_pkey PRIMARY KEY (id);

ALTER TABLE ONLY public.commission_payouts
    ADD CONSTRAINT commission_payouts_pkey PRIMARY KEY (id);

ALTER TABLE ONLY public.commission_rates
    ADD CONSTRAINT commission_rates_pkey PRIMARY KEY (id);

ALTER TABLE ONLY public.course_items
    ADD CONSTRAINT course_items_pkey PRIMARY KEY (course_id, stock_id);

ALTER TABLE ONLY public.courses
    ADD CONSTRAINT courses_pkey PRIMARY KEY (id);

ALTER TABLE ONLY public.customers
    ADD CONSTRAINT customers_pkey PRIMARY KEY (id);

ALTER TABLE ONLY public.employees
    ADD CONSTRAINT employees_pkey PRIMARY KEY (id);

ALTER TABLE ONLY public.appointments
    ADD CONSTRAINT excl_appointments_room_time EXCLUDE USING gist (room_id WITH =, tstzrange(start_at, end_at) WITH &&) WHERE (status IN ('booked', 'done'));

ALTER TABLE ONLY public.order_item_sellers
    ADD CONSTRAINT order_item_sellers_pkey PRIMARY KEY (order_item_id, employee_id);

ALTER TABLE ONLY public.order_items
    ADD CONSTRAINT order_items_pkey PRIMARY KEY (id);

ALTER TABLE ONLY public.orders
    ADD CONSTRAINT orders_pkey PRIMARY KEY (id);

ALTER TABLE ONLY public.payments
    ADD CONSTRAINT payments_pkey PRIMARY KEY (id);

ALTER TABLE ONLY public.rooms
    ADD CONSTRAINT rooms_pkey PRIMARY KEY (id);

ALTER TABLE ONLY public.service_usages
    ADD CONSTRAINT service_usages_pkey PRIMARY KEY (id);

ALTER TABLE ONLY public.stock_containers
    ADD CONSTRAINT stock_containers_pkey PRIMARY KEY (id);

ALTER TABLE ONLY public.stock_logs
    ADD CONSTRAINT stock_logs_pkey PRIMARY KEY (id);

ALTER TABLE ONLY public.stocks
    ADD CONSTRAINT stocks_pkey PRIMARY KEY (id);

ALTER TABLE ONLY public.tier_changes
    ADD CONSTRAINT tier_changes_pkey PRIMARY KEY (id);

ALTER TABLE ONLY public.usage_staff
    ADD CONSTRAINT usage_staff_pkey PRIMARY KEY (usage_id, employee_id);

ALTER TABLE ONLY public.users
    ADD CONSTRAINT users_pkey PRIMARY KEY (id);

CREATE INDEX idx_appointment_staff_employee_id ON public.appointment_staff USING btree (employee_id);

CREATE INDEX idx_appointments_customer_id ON public.appointments USING btree (customer_id);

CREATE INDEX idx_appointments_start_at ON public.appointments USING btree (start_at);

CREATE UNIQUE INDEX idx_branches_code ON public.branches USING btree (code);

CREATE INDEX idx_commission_payouts_employee_id ON public.commission_payouts USING btree (employee_id);

CREATE INDEX idx_courses_deleted_at ON public.courses USING btree (deleted_at);

CREATE UNIQUE INDEX idx_courses_name_active ON public.courses USING btree (name) WHERE (deleted_at IS NULL);

CREATE UNIQUE INDEX idx_customers_hn_no ON public.customers USING btree (hn_no);

CREATE INDEX idx_customers_tel ON public.customers USING btree (tel);

CREATE INDEX idx_employees_branch_id ON public.employees USING btree (branch_id);

CREATE INDEX idx_order_item_sellers_employee_id ON public.order_item_sellers USING btree (employee_id);

CREATE INDEX idx_orders_branch_date ON public.orders USING btree (branch_id, order_date);

CREATE INDEX idx_orders_customer_id ON public.orders USING btree (customer_id);

CREATE UNIQUE INDEX idx_orders_order_no ON public.orders USING btree (order_no);

CREATE INDEX idx_payments_order_id ON public.payments USING btree (order_id);

CREATE INDEX idx_payments_paid_at ON public.payments USING btree (paid_at);

CREATE INDEX idx_service_usages_order_item_id ON public.service_usages USING btree (order_item_id);

CREATE INDEX idx_service_usages_used_at ON public.service_usages USING btree (used_at);

CREATE INDEX idx_stock_containers_closed_at ON public.stock_containers USING btree (closed_at);

CREATE INDEX idx_stock_logs_balance ON public.stock_logs USING btree (stock_id, branch_id) INCLUDE (qty_change);

CREATE INDEX idx_stock_logs_branch_created ON public.stock_logs USING btree (branch_id, created_at DESC);

CREATE INDEX idx_stock_logs_stock_qty ON public.stock_logs USING btree (stock_id) INCLUDE (qty_change);

CREATE INDEX idx_stocks_deleted_at ON public.stocks USING btree (deleted_at);

CREATE UNIQUE INDEX idx_stocks_name_active ON public.stocks USING btree (name) WHERE (deleted_at IS NULL);

CREATE INDEX idx_tier_changes_customer_id ON public.tier_changes USING btree (customer_id);

CREATE INDEX idx_usage_staff_employee_id ON public.usage_staff USING btree (employee_id);

CREATE UNIQUE INDEX idx_users_username ON public.users USING btree (username);

CREATE UNIQUE INDEX uq_order_items_order_line ON public.order_items USING btree (order_id, line_no);

ALTER TABLE ONLY public.appointment_staff
    ADD CONSTRAINT fk_appointment_staff_appointment FOREIGN KEY (appointment_id) REFERENCES public.appointments(id);

ALTER TABLE ONLY public.appointment_staff
    ADD CONSTRAINT fk_appointment_staff_employee FOREIGN KEY (employee_id) REFERENCES public.employees(id);

ALTER TABLE ONLY public.appointments
    ADD CONSTRAINT fk_appointments_customer FOREIGN KEY (customer_id) REFERENCES public.customers(id);

ALTER TABLE ONLY public.appointments
    ADD CONSTRAINT fk_appointments_room FOREIGN KEY (room_id) REFERENCES public.rooms(id);

ALTER TABLE ONLY public.commission_payouts
    ADD CONSTRAINT fk_commission_payouts_employee FOREIGN KEY (employee_id) REFERENCES public.employees(id);

ALTER TABLE ONLY public.course_items
    ADD CONSTRAINT fk_course_items_stock FOREIGN KEY (stock_id) REFERENCES public.stocks(id);

ALTER TABLE ONLY public.course_items
    ADD CONSTRAINT fk_courses_items FOREIGN KEY (course_id) REFERENCES public.courses(id);

ALTER TABLE ONLY public.employees
    ADD CONSTRAINT fk_employees_branch FOREIGN KEY (branch_id) REFERENCES public.branches(id);

ALTER TABLE ONLY public.order_item_sellers
    ADD CONSTRAINT fk_order_item_sellers_employee FOREIGN KEY (employee_id) REFERENCES public.employees(id);

ALTER TABLE ONLY public.order_item_sellers
    ADD CONSTRAINT fk_order_item_sellers_order_item FOREIGN KEY (order_item_id) REFERENCES public.order_items(id);

ALTER TABLE ONLY public.order_item_sellers
    ADD CONSTRAINT fk_order_item_sellers_payout FOREIGN KEY (payout_id) REFERENCES public.commission_payouts(id);

ALTER TABLE ONLY public.order_items
    ADD CONSTRAINT fk_order_items_course FOREIGN KEY (course_id) REFERENCES public.courses(id);

ALTER TABLE ONLY public.order_items
    ADD CONSTRAINT fk_order_items_order FOREIGN KEY (order_id) REFERENCES public.orders(id);

ALTER TABLE ONLY public.order_items
    ADD CONSTRAINT fk_order_items_stock FOREIGN KEY (stock_id) REFERENCES public.stocks(id);

ALTER TABLE ONLY public.orders
    ADD CONSTRAINT fk_orders_branch FOREIGN KEY (branch_id) REFERENCES public.branches(id);

ALTER TABLE ONLY public.orders
    ADD CONSTRAINT fk_orders_customer FOREIGN KEY (customer_id) REFERENCES public.customers(id);

ALTER TABLE ONLY public.payments
    ADD CONSTRAINT fk_payments_order FOREIGN KEY (order_id) REFERENCES public.orders(id);

ALTER TABLE ONLY public.rooms
    ADD CONSTRAINT fk_rooms_branch FOREIGN KEY (branch_id) REFERENCES public.branches(id);

ALTER TABLE ONLY public.service_usages
    ADD CONSTRAINT fk_service_usages_branch FOREIGN KEY (branch_id) REFERENCES public.branches(id);

ALTER TABLE ONLY public.service_usages
    ADD CONSTRAINT fk_service_usages_course FOREIGN KEY (course_id) REFERENCES public.courses(id);

ALTER TABLE ONLY public.service_usages
    ADD CONSTRAINT fk_service_usages_order_item FOREIGN KEY (order_item_id) REFERENCES public.order_items(id);

ALTER TABLE ONLY public.stock_containers
    ADD CONSTRAINT fk_stock_containers_branch FOREIGN KEY (branch_id) REFERENCES public.branches(id);

ALTER TABLE ONLY public.stock_containers
    ADD CONSTRAINT fk_stock_containers_stock FOREIGN KEY (stock_id) REFERENCES public.stocks(id);

ALTER TABLE ONLY public.stock_logs
    ADD CONSTRAINT fk_stock_logs_branch FOREIGN KEY (branch_id) REFERENCES public.branches(id);

ALTER TABLE ONLY public.stock_logs
    ADD CONSTRAINT fk_stock_logs_employee FOREIGN KEY (employee_id) REFERENCES public.employees(id);

ALTER TABLE ONLY public.stock_logs
    ADD CONSTRAINT fk_stock_logs_order_item FOREIGN KEY (order_item_id) REFERENCES public.order_items(id);

ALTER TABLE ONLY public.stock_logs
    ADD CONSTRAINT fk_stock_logs_stock FOREIGN KEY (stock_id) REFERENCES public.stocks(id);

ALTER TABLE ONLY public.stock_logs
    ADD CONSTRAINT fk_stock_logs_usage FOREIGN KEY (usage_id) REFERENCES public.service_usages(id);

ALTER TABLE ONLY public.tier_changes
    ADD CONSTRAINT fk_tier_changes_changed_by_user FOREIGN KEY (changed_by) REFERENCES public.users(id);

ALTER TABLE ONLY public.tier_changes
    ADD CONSTRAINT fk_tier_changes_customer FOREIGN KEY (customer_id) REFERENCES public.customers(id);

ALTER TABLE ONLY public.usage_staff
    ADD CONSTRAINT fk_usage_staff_employee FOREIGN KEY (employee_id) REFERENCES public.employees(id);

ALTER TABLE ONLY public.usage_staff
    ADD CONSTRAINT fk_usage_staff_payout FOREIGN KEY (payout_id) REFERENCES public.commission_payouts(id);

ALTER TABLE ONLY public.usage_staff
    ADD CONSTRAINT fk_usage_staff_usage FOREIGN KEY (usage_id) REFERENCES public.service_usages(id);

ALTER TABLE ONLY public.users
    ADD CONSTRAINT fk_users_branch FOREIGN KEY (branch_id) REFERENCES public.branches(id);

-- +goose Down
DROP TABLE IF EXISTS public.appointment_staff CASCADE;
DROP TABLE IF EXISTS public.appointments CASCADE;
DROP TABLE IF EXISTS public.branches CASCADE;
DROP TABLE IF EXISTS public.commission_payouts CASCADE;
DROP TABLE IF EXISTS public.commission_rates CASCADE;
DROP TABLE IF EXISTS public.course_items CASCADE;
DROP TABLE IF EXISTS public.courses CASCADE;
DROP TABLE IF EXISTS public.customers CASCADE;
DROP TABLE IF EXISTS public.employees CASCADE;
DROP TABLE IF EXISTS public.order_item_sellers CASCADE;
DROP TABLE IF EXISTS public.order_items CASCADE;
DROP TABLE IF EXISTS public.orders CASCADE;
DROP TABLE IF EXISTS public.payments CASCADE;
DROP TABLE IF EXISTS public.rooms CASCADE;
DROP TABLE IF EXISTS public.service_usages CASCADE;
DROP TABLE IF EXISTS public.stock_containers CASCADE;
DROP TABLE IF EXISTS public.stock_logs CASCADE;
DROP TABLE IF EXISTS public.stocks CASCADE;
DROP TABLE IF EXISTS public.tier_changes CASCADE;
DROP TABLE IF EXISTS public.usage_staff CASCADE;
DROP TABLE IF EXISTS public.users CASCADE;
DROP EXTENSION IF EXISTS btree_gist;
