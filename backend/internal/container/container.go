package container

// For Dependency Injection

import (
	"backend/config"
	"backend/internal/authentication"
	"backend/internal/branch"
	"backend/internal/course"
	"backend/internal/customer"
	"backend/internal/employee"
	"backend/internal/order"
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

	// Initialize Branch / Employee (อ่านอย่างเดียว handler เรียก repository ตรง ไม่มี service)
	branchRepository := branch.NewRepository(db)
	branchHandler := branch.NewHandler(branchRepository)
	employeeRepository := employee.NewRepository(db)
	employeeHandler := employee.NewHandler(employeeRepository)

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
