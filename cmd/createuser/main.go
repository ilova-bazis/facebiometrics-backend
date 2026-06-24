package main

import (
	"context"
	"flag"
	"fmt"
	"os"

	"github.com/joho/godotenv"

	"face-biometrics-backend/internal/auth"
	"face-biometrics-backend/internal/config"
	"face-biometrics-backend/internal/db"
	"face-biometrics-backend/internal/domain"
)

func main() {
	_ = godotenv.Load()

	var (
		username    = flag.String("username", "", "Username for the new user")
		password    = flag.String("password", "", "Password for the new user")
		displayName = flag.String("display-name", "", "Display name for the new user")
		role        = flag.String("role", "curator", "Role: admin, curator, or reviewer")
	)
	flag.Parse()

	if *username == "" || *password == "" {
		fmt.Fprintln(os.Stderr, "usage: createuser --username=... --password=... [--display-name=...] [--role=...]")
		os.Exit(1)
	}

	if !isValidRole(*role) {
		fmt.Fprintf(os.Stderr, "invalid role: %s (must be admin, curator, or reviewer)\n", *role)
		os.Exit(1)
	}

	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "failed to load config: %v\n", err)
		os.Exit(1)
	}

	ctx := context.Background()
	pool, err := db.Connect(ctx, cfg.DatabaseURL, "migrations")
	if err != nil {
		fmt.Fprintf(os.Stderr, "failed to connect to database: %v\n", err)
		os.Exit(1)
	}
	defer pool.Close()

	userStore := db.NewUserStore(pool)

	existing, err := userStore.GetUserByUsername(ctx, *username)
	if err != nil {
		fmt.Fprintf(os.Stderr, "failed to check existing user: %v\n", err)
		os.Exit(1)
	}
	if existing != nil {
		fmt.Fprintf(os.Stderr, "user %s already exists\n", *username)
		os.Exit(1)
	}

	hash, err := auth.HashPassword(*password)
	if err != nil {
		fmt.Fprintf(os.Stderr, "failed to hash password: %v\n", err)
		os.Exit(1)
	}

	if *displayName == "" {
		*displayName = *username
	}

	user := &domain.User{
		ID:           db.GenerateID(db.PrefixUser),
		Username:     *username,
		PasswordHash: hash,
		DisplayName:  *displayName,
		Role:         domain.Role(*role),
	}

	if err := userStore.CreateUser(ctx, user); err != nil {
		fmt.Fprintf(os.Stderr, "failed to create user: %v\n", err)
		os.Exit(1)
	}

	fmt.Printf("Created user %s with role %s (id: %s)\n", user.Username, user.Role, user.ID)
}

func isValidRole(role string) bool {
	switch domain.Role(role) {
	case domain.RoleAdmin, domain.RoleCurator, domain.RoleReviewer:
		return true
	}
	return false
}
