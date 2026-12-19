package stockcontainer

import (
	"context"
	"errors"
	"time"

	"backend/internal/models"
	stocklog "backend/internal/stock-log"
	_package "backend/package"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const logTypeOpen = "open"

var (
	// กระปุกของสาขาอื่นก็ตอบแบบนี้ ไม่บอกว่ามีอยู่จริง
	errContainerNotFound = _package.NewAppError("Container not found", _package.CodeNotFound, "container not found")
	errAlreadyClosed     = _package.NewAppError("Container already closed", _package.CodeConflict, "container is already closed")
)

type Repository interface {
	OpenContainer(ctx context.Context, stockId, branchId, employeeId string) (models.StockContainer, int64, error)
	CloseContainer(ctx context.Context, containerId, branchId, reason string) (models.StockContainer, error)
}

type repository struct {
	db *gorm.DB
}

func NewRepository(db *gorm.DB) Repository {
	return &repository{db: db}
}

// OpenContainer สร้างกระปุก + stock_logs (open, -1) ใน transaction เดียว พังอย่างใดอย่างหนึ่ง = ไม่เกิดทั้งคู่
// ล็อกแถวสินค้าก่อนเช็คยอด คนที่กดเปิดพร้อมกันจึงต้องรอคิว สต็อกไม่ติดลบ
// คืนกระปุกที่สร้าง กับจำนวนกระปุกใบอื่นที่เปิดค้างอยู่ก่อนแล้ว
func (r *repository) OpenContainer(ctx context.Context, stockId, branchId, employeeId string) (models.StockContainer, int64, error) {
	container := models.StockContainer{StockID: stockId, BranchID: branchId}
	var otherOpen int64

	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := stocklog.LockStock(tx, stockId); err != nil {
			return err
		}
		if err := stocklog.CheckEnoughStock(tx, stockId, branchId, 1); err != nil {
			return err
		}
		if err := tx.Model(&models.StockContainer{}).
			Where("stock_id = ? AND branch_id = ? AND closed_at IS NULL", stockId, branchId).
			Count(&otherOpen).Error; err != nil {
			return err
		}
		if err := tx.Create(&container).Error; err != nil {
			return err
		}
		return tx.Create(&models.StockLog{
			StockID:    stockId,
			BranchID:   branchId,
			EmployeeID: employeeId,
			LogType:    logTypeOpen,
			QtyChange:  -1,
			CreatedAt:  container.OpenedAt, // เวลาเดียวกับกระปุก
		}).Error
	})
	if err != nil {
		return models.StockContainer{}, 0, err
	}
	return container, otherOpen, nil
}

// CloseContainer ใส่ closed_at, close_reason, uses_count พร้อมกัน (DB มี CHECK บังคับ)
// ไม่สร้าง stock_logs เพราะตัดสต็อกไปแล้วตอนเปิด
// branchId ว่าง = ทุกสาขา (service เป็นคนตัดสินว่าใครใช้แบบนี้ได้)
// ล็อกที่แถวกระปุก ไม่ใช่แถวสินค้า: กดปิดพร้อมกันสำเร็จแค่คนเดียว และกระปุกของสินค้าที่ถูกลบไปแล้วยังปิดได้
func (r *repository) CloseContainer(ctx context.Context, containerId, branchId, reason string) (models.StockContainer, error) {
	var container models.StockContainer

	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		query := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ?", containerId)
		if branchId != "" {
			query = query.Where("branch_id = ?", branchId)
		}
		if err := query.First(&container).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return errContainerNotFound
			}
			return err
		}
		if container.ClosedAt != nil {
			return errAlreadyClosed
		}

		closedAt := time.Now().Truncate(time.Microsecond) // ความละเอียดเท่าที่ Postgres เก็บ
		usesCount, err := countUses(tx, container, closedAt)
		if err != nil {
			return err
		}
		container.ClosedAt, container.CloseReason, container.UsesCount = &closedAt, &reason, &usesCount

		return tx.Model(&container).Select("closed_at", "close_reason", "uses_count").Updates(&container).Error
	})
	if err != nil {
		return models.StockContainer{}, err
	}
	return container, nil
}

// countUses นับว่ากระปุกนี้ถูกใช้ไปกี่ครั้ง ตั้งแต่เปิดจนถึง closedAt (ไม่รวม closedAt)
//   - นับเป็น "ครั้งของกระปุก" = ผลรวม course_items.use_qty หน่วยเดียวกับ stocks.uses_per_unit
//   - คอร์สของการใช้บริการ: VIP อยู่ที่ service_usages.course_id ส่วนคอร์สที่ซื้อปกติอยู่ที่ order_items.course_id
//   - เปิดซ้อนกัน: นับให้ใบที่เปิดล่าสุดในบรรดาใบที่ยังเปิดอยู่ ณ เวลาที่ใช้ (เปิดเวลาเดียวกันใช้ id ตัดสิน)
//     การใช้ 1 ครั้งจึงเข้ากระปุกใบเดียวเสมอ
func countUses(tx *gorm.DB, container models.StockContainer, closedAt time.Time) (int, error) {
	var uses int
	err := tx.Raw(`
		SELECT COALESCE(SUM(ci.use_qty), 0)
		FROM service_usages su
		JOIN order_items oi ON oi.id = su.order_item_id
		JOIN course_items ci ON ci.course_id = COALESCE(su.course_id, oi.course_id)
		WHERE ci.stock_id = @stock_id
		  AND su.branch_id = @branch_id
		  AND su.used_at >= @opened_at
		  AND su.used_at < @closed_at
		  AND NOT EXISTS (
		    SELECT 1
		    FROM stock_containers newer
		    WHERE newer.stock_id = @stock_id
		      AND newer.branch_id = @branch_id
		      AND (newer.opened_at, newer.id) > (@opened_at, @id)
		      AND newer.opened_at <= su.used_at
		      AND (newer.closed_at IS NULL OR newer.closed_at > su.used_at)
		  )`,
		map[string]any{
			"id":        container.ID,
			"stock_id":  container.StockID,
			"branch_id": container.BranchID,
			"opened_at": container.OpenedAt,
			"closed_at": closedAt,
		}).Scan(&uses).Error
	return uses, err
}
