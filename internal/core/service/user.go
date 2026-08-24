package service

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"

	"golang.org/x/crypto/bcrypt"

	"backend-challenge/internal/core/domain"
	"backend-challenge/internal/core/port"
)

var emailPattern = regexp.MustCompile(`^[^@\s]+@[^@\s]+\.[^@\s]+$`)

const (
	minPasswordLen = 8
	maxPasswordLen = 72
	maxNameLen     = 100
	maxEmailLen    = 254
)

type UserService struct {
	repo     port.UserRepository
	tokens   port.TokenProvider
	hashCost int
}

var _ port.UserService = (*UserService)(nil)

type Option func(*UserService)

func WithHashCost(cost int) Option {
	return func(s *UserService) { s.hashCost = cost }
}

func NewUserService(repo port.UserRepository, tokens port.TokenProvider, opts ...Option) *UserService {
	s := &UserService{repo: repo, tokens: tokens, hashCost: bcrypt.DefaultCost}
	for _, opt := range opts {
		opt(s)
	}
	return s
}

func (s *UserService) Register(ctx context.Context, in port.RegisterInput) (*domain.User, error) {
	in.Name = strings.TrimSpace(in.Name)
	in.Email = normalizeEmail(in.Email)

	if err := validateName(in.Name); err != nil {
		return nil, err
	}
	if err := validateEmail(in.Email); err != nil {
		return nil, err
	}
	if err := validatePassword(in.Password); err != nil {
		return nil, err
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(in.Password), s.hashCost)
	if err != nil {
		return nil, fmt.Errorf("hash password: %w", err)
	}

	return s.repo.Create(ctx, &domain.User{
		Name:         in.Name,
		Email:        in.Email,
		PasswordHash: string(hash),
	})
}

func (s *UserService) Login(ctx context.Context, email, password string) (*port.LoginResult, error) {
	email = normalizeEmail(email)
	if email == "" || password == "" {
		return nil, domain.ErrInvalidCredentials
	}

	user, err := s.repo.GetByEmail(ctx, email)
	if err != nil {
		if errors.Is(err, domain.ErrUserNotFound) {
			return nil, domain.ErrInvalidCredentials
		}
		return nil, err
	}

	if bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(password)) != nil {
		return nil, domain.ErrInvalidCredentials
	}

	token, expiresAt, err := s.tokens.Generate(user.ID, user.Email)
	if err != nil {
		return nil, fmt.Errorf("generate token: %w", err)
	}

	return &port.LoginResult{Token: token, ExpiresAt: expiresAt, User: user}, nil
}

func (s *UserService) GetByID(ctx context.Context, id string) (*domain.User, error) {
	return s.repo.GetByID(ctx, id)
}

func (s *UserService) List(ctx context.Context) ([]domain.User, error) {
	return s.repo.List(ctx)
}

func (s *UserService) Update(ctx context.Context, id string, update domain.UserUpdate) (*domain.User, error) {
	if update.Name == nil && update.Email == nil {
		return nil, domain.NewValidationError("body", "at least one of name or email must be provided")
	}
	if update.Name != nil {
		trimmed := strings.TrimSpace(*update.Name)
		if err := validateName(trimmed); err != nil {
			return nil, err
		}
		update.Name = &trimmed
	}
	if update.Email != nil {
		normalized := normalizeEmail(*update.Email)
		if err := validateEmail(normalized); err != nil {
			return nil, err
		}
		update.Email = &normalized
	}
	return s.repo.Update(ctx, id, update)
}

func (s *UserService) Delete(ctx context.Context, id string) error {
	return s.repo.Delete(ctx, id)
}

func normalizeEmail(email string) string {
	return strings.ToLower(strings.TrimSpace(email))
}

func validateName(name string) error {
	if name == "" {
		return domain.NewValidationError("name", "is required")
	}
	if utf8.RuneCountInString(name) > maxNameLen {
		return domain.NewValidationError("name", fmt.Sprintf("must be at most %d characters", maxNameLen))
	}
	return nil
}

func validateEmail(email string) error {
	if email == "" {
		return domain.NewValidationError("email", "is required")
	}
	if len(email) > maxEmailLen || !emailPattern.MatchString(email) {
		return domain.NewValidationError("email", "is not a valid email address")
	}
	return nil
}

func validatePassword(password string) error {
	if password == "" {
		return domain.NewValidationError("password", "is required")
	}
	if len(password) < minPasswordLen {
		return domain.NewValidationError("password", fmt.Sprintf("must be at least %d characters", minPasswordLen))
	}
	if len(password) > maxPasswordLen {
		return domain.NewValidationError("password", fmt.Sprintf("must be at most %d bytes", maxPasswordLen))
	}
	return nil
}
