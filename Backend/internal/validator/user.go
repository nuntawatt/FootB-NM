package validator

import (
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"unicode"
)

const (
	minUsernameLen = 3
	maxUsernameLen = 10
	maxEmailLen    = 255
	minPasswordLen = 6
	maxPasswordLen = 72 // ข้อจำกัดสูงสุดของ Bcrypt Hashing Algorithm
)

var (
	emailRegex    = regexp.MustCompile(`^[a-zA-Z0-9._%+\-]+@[a-zA-Z0-9.\-]+\.[a-zA-Z]{2,}$`)
	usernameRegex = regexp.MustCompile(`^[a-zA-Z0-9_]+$`)
)

type RegisterInput struct {
	Username        string `json:"username"`
	Email           string `json:"email"`
	Password        string `json:"password"`
	ConfirmPassword string `json:"confirm_password"`
	AvatarURL       string `json:"avatar_url"`
}

func (r *RegisterInput) Sanitize() {
	r.Username = strings.TrimSpace(r.Username)
	r.Email = strings.ToLower(strings.TrimSpace(r.Email))
	r.AvatarURL = strings.TrimSpace(r.AvatarURL)
}

func (r *RegisterInput) Validate() error {
	r.Sanitize()

	if err := validateUsername(r.Username); err != nil {
		return err
	}
	if err := validateEmail(r.Email); err != nil {
		return err
	}
	if err := validatePassword(r.Password); err != nil {
		return err
	}
	if r.ConfirmPassword == "" {
		return errors.New("confirm_password is required")
	}
	if r.Password != r.ConfirmPassword {
		return errors.New("passwords do not match")
	}
	if r.AvatarURL != "" {
		if err := validateHTTPURL(r.AvatarURL, "avatar_url"); err != nil {
			return err
		}
	}

	return nil
}

type LoginInput struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

func (l *LoginInput) Sanitize() {
	l.Email = strings.TrimSpace(l.Email)
}

func (l *LoginInput) Validate() error {
	l.Sanitize()

	if l.Email == "" {
		return errors.New("email or username is required")
	}
	if l.Password == "" {
		return errors.New("password is required")
	}
	return nil
}

type UpdateProfileInput struct {
	Username  string `json:"username"`
	AvatarURL string `json:"avatar_url"`
}

func (u *UpdateProfileInput) Sanitize() {
	u.Username = strings.TrimSpace(u.Username)
	u.AvatarURL = strings.TrimSpace(u.AvatarURL)
}

func (u *UpdateProfileInput) Validate() error {
	u.Sanitize()

	if u.Username == "" && u.AvatarURL == "" {
		return errors.New("at least one field (username or avatar_url) must be provided to update")
	}
	if u.Username != "" {
		if err := validateUsername(u.Username); err != nil {
			return err
		}
	}
	if u.AvatarURL != "" {
		if err := validateHTTPURL(u.AvatarURL, "avatar_url"); err != nil {
			return err
		}
	}
	return nil
}

// Helper Functions สำหรับ Validation กลางตามหลัก DRY

func validateUsername(username string) error {
	if username == "" {
		return errors.New("username is required")
	}
	if len(username) < minUsernameLen || len(username) > maxUsernameLen {
		return fmt.Errorf("username must be between %d and %d characters", minUsernameLen, maxUsernameLen)
	}
	if !usernameRegex.MatchString(username) {
		return errors.New("username can only contain letters, numbers, and underscores (no spaces or special characters)")
	}
	return nil
}

func validateEmail(email string) error {
	if email == "" {
		return errors.New("email is required")
	}
	if len(email) > maxEmailLen {
		return fmt.Errorf("email cannot exceed %d characters", maxEmailLen)
	}
	if !emailRegex.MatchString(email) {
		return errors.New("invalid email address format (e.g. user@example.com)")
	}
	return nil
}

func validatePassword(password string) error {
	if password == "" {
		return errors.New("password is required")
	}
	if len(password) < minPasswordLen {
		return fmt.Errorf("password must be at least %d characters", minPasswordLen)
	}
	if len(password) > maxPasswordLen {
		return fmt.Errorf("password cannot exceed %d characters", maxPasswordLen)
	}

	var hasLetter, hasNumber bool
	for _, ch := range password {
		switch {
		case unicode.IsLetter(ch):
			hasLetter = true
		case unicode.IsNumber(ch):
			hasNumber = true
		}
		if hasLetter && hasNumber {
			break
		}
	}
	if !hasLetter || !hasNumber {
		return errors.New("password must contain at least one letter and one number")
	}
	return nil
}

func validateHTTPURL(rawURL, fieldName string) error {
	u, err := url.ParseRequestURI(rawURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return fmt.Errorf("%s must be a valid HTTP or HTTPS URL", fieldName)
	}
	return nil
}
