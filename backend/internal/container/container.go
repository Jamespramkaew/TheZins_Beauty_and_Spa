package container

// For Dependency Injection

import (
	"backend/config"
	"backend/internal/appointment"
	"backend/internal/authentication"
	"backend/internal/branch"
	branchaccount "backend/internal/branch-account"
	"backend/internal/course"
	"backend/internal/customer"
	"backend/internal/employee"
	"backend/internal/order"
	"backend/internal/room"
	serviceusage "backend/internal/service-usage"
	"backend/internal/stock"
	stockcontainer "backend/internal/stock-container"
	stocklog "backend/internal/stock-log"

	"gorm.io/gorm"
)

type Container struct {
	DB *gorm.DB

	// Handlers
	AuthHandler           *authentication.Handler
	CustomerHandler       *customer.Handler
	OrderHandler          *order.Handler
	StockHandler          *stock.Handler
	StockLogHandler       *stocklog.Handler
	StockContainerHandler *stockcontainer.Handler
	CourseHandler         *course.Handler
	BranchHandler         *branch.Handler
	EmployeeHandler       *employee.Handler
	BranchAccountHandler  *branchaccount.Handler
	ServiceUsageHandler   *serviceusage.Handler
	RoomHandler           *room.Handler
	AppointmentHandler    *appointment.Handler
}

func NewContainer(db *gorm.DB, cfg *config.Config) *Container {
	// Initialize Authentication Module
	authRepository := authentication.NewRepository(db)
	authService := authentication.NewService(authRepository)
	authHandler := authentication.NewHandler(authService)

	// Initialize Customer Module
	customerRepository := customer.NewRepository(db)
	customerService := customer.NewService(customerRepository)
	customerHandler := customer.NewHandler(customerService)

	// Initialize Order Module
	orderRepository := order.NewRepository(db)
	orderService := order.NewService(orderRepository)
	orderHandler := order.NewHandler(orderService)

	// Initialize Stock Module
	stockRepository := stock.NewRepository(db)
	stockService := stock.NewService(stockRepository)
	stockHandler := stock.NewHandler(stockService)

	// Initialize Branch (อ่านอย่างเดียว handler เรียก repository ตรง ไม่มี service)
	branchRepository := branch.NewRepository(db)
	branchHandler := branch.NewHandler(branchRepository)

	// Initialize Employee (stock-log / stock-container ใช้ employeeRepository ตรงเพื่อตรวจพนักงาน)
	employeeRepository := employee.NewRepository(db)
	employeeService := employee.NewService(employeeRepository, branchRepository) // branch: ตรวจสาขาตอนเพิ่ม/ย้ายพนักงาน
	employeeHandler := employee.NewHandler(employeeService)

	// Initialize Stock Log Module
	stockLogRepository := stocklog.NewRepository(db)
	stockLogService := stocklog.NewService(stockLogRepository, stockRepository, branchRepository, employeeRepository)
	stockLogHandler := stocklog.NewHandler(stockLogService)

	// Initialize Stock Container Module (เปิด/ปิดกระปุก)
	stockContainerRepository := stockcontainer.NewRepository(db)
	stockContainerService := stockcontainer.NewService(stockContainerRepository, stockRepository, branchRepository, employeeRepository)
	stockContainerHandler := stockcontainer.NewHandler(stockContainerService)

	// Initialize Course Module
	courseRepository := course.NewRepository(db)
	courseService := course.NewService(courseRepository)
	courseHandler := course.NewHandler(courseService)

	// Initialize Branch Account Module (admin ดู/รีเซ็ตรหัสผ่านบัญชีสาขา)
	branchAccountRepository := branchaccount.NewRepository(db)
	branchAccountService := branchaccount.NewService(branchAccountRepository)
	branchAccountHandler := branchaccount.NewHandler(branchAccountService)

	// Initialize Service Usage Module (คอร์สคงเหลือ / ประวัติการใช้ของลูกค้า)
	serviceUsageRepository := serviceusage.NewRepository(db,
		serviceusage.NoopDeductor{}) // TODO(#56): เปลี่ยนเป็น stocklog เมื่อ merge
	serviceUsageService := serviceusage.NewService(serviceUsageRepository)
	serviceUsageHandler := serviceusage.NewHandler(serviceUsageService)

	// Initialize Room Module (admin เพิ่ม/แก้/ปิดห้อง · ทุกบัญชีดูห้องไว้จองคิว)
	roomRepository := room.NewRepository(db)
	roomService := room.NewService(roomRepository, branchRepository) // branch: ตรวจสาขาตอนเพิ่มห้อง
	roomHandler := room.NewHandler(roomService)

	// Initialize Appointment Module (คิวรายวัน · บัญชีสาขาเห็นแค่สาขาตัวเอง)
	appointmentRepository := appointment.NewRepository(db)
	appointmentService := appointment.NewService(appointmentRepository)
	appointmentHandler := appointment.NewHandler(appointmentService)

	return &Container{
		DB:                    db,
		AuthHandler:           authHandler,
		CustomerHandler:       customerHandler,
		OrderHandler:          orderHandler,
		StockHandler:          stockHandler,
		StockLogHandler:       stockLogHandler,
		StockContainerHandler: stockContainerHandler,
		CourseHandler:         courseHandler,
		BranchHandler:         branchHandler,
		EmployeeHandler:       employeeHandler,
		BranchAccountHandler:  branchAccountHandler,
		ServiceUsageHandler:   serviceUsageHandler,
		RoomHandler:           roomHandler,
		AppointmentHandler:    appointmentHandler,
	}
}

func (c *Container) Close() error {
	if c.DB != nil {
		sqlDB, err := c.DB.DB()
		if err != nil {
			return err
		}
		return sqlDB.Close()
	}
	return nil
}
