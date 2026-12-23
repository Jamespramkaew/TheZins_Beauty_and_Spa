package main

import (
	"flag"
	"log"

	"backend/config"
	"backend/database"
)

func main() {
	// Flags
	reset := flag.Bool("reset", false, "Reset database before seeding")
	flag.Parse()

	log.SetPrefix("[seed] ")
	log.SetFlags(log.Ldate | log.Ltime)

	// Load config
	cfg, err := config.LoadConfig()
	if err != nil {
		log.Fatalf("Failed to load config: %v", err)
	}

	// Connect to database
	db, err := database.Connect(cfg.GetDatabaseDSN())
	if err != nil {
		log.Fatalf("Failed to connect to database: %v", err)
	}

	log.Println("Connected to database")

	// Reset database if flag is set
	if *reset {
		log.Println("Resetting database...")
		if err := database.ResetDatabase(db); err != nil {
			log.Fatalf("Failed to reset database: %v", err)
		}
		log.Println("Database reset completed")
	} else {
		// Run migrations
		if err := database.MigrateUp(db); err != nil {
			log.Fatalf("Failed to run migrations: %v", err)
		}
		log.Println("Migrations completed")
	}

	// Seed data
	log.Println("Starting to seed data...")

	if err := database.SeedBranches(db); err != nil {
		log.Fatalf("Failed to seed branches: %v", err)
	}
	log.Println("✅ Seeded branches")

	if err := database.SeedUsers(db); err != nil {
		log.Fatalf("Failed to seed users: %v", err)
	}
	log.Println("✅ Seeded users")

	if err := database.SeedEmployees(db); err != nil {
		log.Fatalf("Failed to seed employees: %v", err)
	}
	log.Println("✅ Seeded employees")

	if err := database.SeedRooms(db); err != nil {
		log.Fatalf("Failed to seed rooms: %v", err)
	}
	log.Println("✅ Seeded rooms")

	if err := database.SeedCustomers(db); err != nil {
		log.Fatalf("Failed to seed customers: %v", err)
	}
	log.Println("✅ Seeded customers")

	if err := database.SeedAppointments(db); err != nil {
		log.Fatalf("Failed to seed appointments: %v", err)
	}
	log.Println("✅ Seeded appointments (today and tomorrow, Thai time)")

	if err := database.SeedCourses(db); err != nil {
		log.Fatalf("Failed to seed courses: %v", err)
	}
	log.Println("✅ Seeded courses")

	if err := database.SeedStocks(db); err != nil {
		log.Fatalf("Failed to seed stocks: %v", err)
	}
	log.Println("✅ Seeded stocks")

	if err := database.SeedCourseItems(db); err != nil {
		log.Fatalf("Failed to seed course items: %v", err)
	}
	log.Println("✅ Seeded course items")

	if err := database.SeedStockInventory(db); err != nil {
		log.Fatalf("Failed to seed stock inventory: %v", err)
	}
	log.Println("✅ Seeded stock inventory (receive logs, containers, open logs)")

	log.Println("✅ Seeding completed successfully!")
}
