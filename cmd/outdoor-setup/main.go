// outdoor-setup prepares the Outdoor Classroom data. It never changes chess dashboard tables.
//
//	go run ./cmd/outdoor-setup seed                 load the starter data (skips anything that already exists)
//	go run ./cmd/outdoor-setup admin you@mail.com   create a staff login, or change its password
//
// The password is read from the terminal (or OC_ADMIN_PASSWORD), so it never appears in the code.
package main

import (
	"bufio"
	"context"
	"embed"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"os/exec"
	"strings"

	"github.com/madhava-poojari/dashboard-api/internal/config"
	"github.com/madhava-poojari/dashboard-api/internal/models"
	"github.com/madhava-poojari/dashboard-api/internal/store"
	"github.com/madhava-poojari/dashboard-api/internal/utils"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

//go:embed seed/*.json
var seed embed.FS

func main() {
	if len(os.Args) < 2 || (os.Args[1] == "admin" && len(os.Args) != 3) || (os.Args[1] != "admin" && os.Args[1] != "seed") {
		log.Fatal("usage: outdoor-setup seed | outdoor-setup admin <email>")
	}
	cfg, err := config.Load()
	if err != nil {
		log.Fatal(err)
	}
	db, err := store.NewGormStore(cfg)
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()

	if os.Args[1] == "seed" {
		err = loadSeed(context.Background(), db.DB)
	} else {
		err = saveAdmin(db.DB, os.Args[2])
	}
	if err != nil {
		log.Fatal(err)
	}
}

func saveAdmin(db *gorm.DB, email string) error {
	email = strings.ToLower(strings.TrimSpace(email))
	if !strings.Contains(email, "@") {
		return fmt.Errorf("%q is not an email address", email)
	}
	password := os.Getenv("OC_ADMIN_PASSWORD")
	if password == "" {
		var err error
		if password, err = askPassword(); err != nil {
			return err
		}
	}
	if len(password) < 10 || len(password) > 200 {
		return fmt.Errorf("the password needs at least 10 characters")
	}
	hash, err := utils.HashPassword(password)
	if err != nil {
		return err
	}
	admin := models.OCAdmin{ID: "OCA" + strings.ToUpper(utils.RandomToken()[:7]), Email: email, PasswordHash: hash}
	err = db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "email"}},
			DoUpdates: clause.AssignmentColumns([]string{"password_hash"}),
		}).Create(&admin).Error; err != nil {
			return err
		}
		// a new password logs out every existing session of this person
		return tx.Exec("DELETE FROM oc_refresh_tokens WHERE admin_id IN (SELECT id FROM oc_admins WHERE email = ?)", email).Error
	})
	if err == nil {
		fmt.Println("Login saved for", email)
	}
	return err
}

func askPassword() (string, error) {
	fmt.Print("New password (at least 10 characters): ")
	echo := func(mode string) { // hide the typed password; does nothing when there is no terminal
		cmd := exec.Command("stty", mode)
		cmd.Stdin = os.Stdin
		_ = cmd.Run()
	}
	echo("-echo")
	defer fmt.Println()
	defer echo("echo")
	line, err := bufio.NewReader(os.Stdin).ReadString('\n')
	return strings.TrimRight(line, "\r\n"), err
}

func loadSeed(ctx context.Context, db *gorm.DB) error {
	// never overwrite staff edits; Session() lets this be reused for different tables
	keep := db.WithContext(ctx).Clauses(clause.OnConflict{DoNothing: true}).Session(&gorm.Session{})

	files, err := seed.ReadDir("seed")
	if err != nil {
		return err
	}
	for _, f := range files {
		name := strings.TrimSuffix(f.Name(), ".json")
		if name == "events" || name == "albums" {
			continue
		}
		data, err := seed.ReadFile("seed/" + f.Name())
		if err != nil {
			return err
		}
		if err := keep.Create(&models.OCContent{Name: name, Data: string(data)}).Error; err != nil {
			return err
		}
	}

	var events []models.OCEvent
	if err := readSeed("events", &events); err != nil {
		return err
	}
	var count int64
	if err := db.Model(&models.OCEvent{}).Count(&count).Error; err != nil {
		return err
	}
	if count == 0 { // only an empty calendar: deleted starter events must not come back
		if err := keep.Create(&events).Error; err != nil {
			return err
		}
	}

	var albums []struct {
		Title, Date string
		Photos      []string
	}
	if err := readSeed("albums", &albums); err != nil {
		return err
	}
	if err := db.Model(&models.OCAlbum{}).Count(&count).Error; err != nil {
		return err
	}
	if count == 0 {
		for i, a := range albums {
			album := models.OCAlbum{Slug: fmt.Sprintf("starter-%d", i+1), Title: a.Title, Date: a.Date}
			for n, photo := range a.Photos {
				album.Photos = append(album.Photos, models.OCPhoto{URLSuffix: photo, Position: n + 1})
			}
			if err := db.Create(&album).Error; err != nil {
				return err
			}
		}
	}
	fmt.Println("Starter data is in place.")
	return nil
}

func readSeed(name string, into any) error {
	data, err := seed.ReadFile("seed/" + name + ".json")
	if err != nil {
		return err
	}
	return json.Unmarshal(data, into)
}
