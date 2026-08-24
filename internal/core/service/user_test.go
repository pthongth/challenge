package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"

	"backend-challenge/internal/core/domain"
	"backend-challenge/internal/core/port"
)

type mockRepo struct {
	createFn     func(ctx context.Context, u *domain.User) (*domain.User, error)
	getByIDFn    func(ctx context.Context, id string) (*domain.User, error)
	getByEmailFn func(ctx context.Context, email string) (*domain.User, error)
	listFn       func(ctx context.Context) ([]domain.User, error)
	updateFn     func(ctx context.Context, id string, upd domain.UserUpdate) (*domain.User, error)
	deleteFn     func(ctx context.Context, id string) error
	countFn      func(ctx context.Context) (int64, error)
}

func (m *mockRepo) Create(ctx context.Context, u *domain.User) (*domain.User, error) {
	return m.createFn(ctx, u)
}
func (m *mockRepo) GetByID(ctx context.Context, id string) (*domain.User, error) {
	return m.getByIDFn(ctx, id)
}
func (m *mockRepo) GetByEmail(ctx context.Context, email string) (*domain.User, error) {
	return m.getByEmailFn(ctx, email)
}
func (m *mockRepo) List(ctx context.Context) ([]domain.User, error) { return m.listFn(ctx) }
func (m *mockRepo) Update(ctx context.Context, id string, upd domain.UserUpdate) (*domain.User, error) {
	return m.updateFn(ctx, id, upd)
}
func (m *mockRepo) Delete(ctx context.Context, id string) error { return m.deleteFn(ctx, id) }
func (m *mockRepo) Count(ctx context.Context) (int64, error)    { return m.countFn(ctx) }

type mockTokens struct {
	generateFn func(userID, email string) (string, time.Time, error)
}

func (m *mockTokens) Generate(userID, email string) (string, time.Time, error) {
	return m.generateFn(userID, email)
}
func (m *mockTokens) Validate(string) (*port.TokenClaims, error) {
	return nil, errors.New("not implemented")
}

func newService(repo port.UserRepository, tokens port.TokenProvider) *UserService {
	return NewUserService(repo, tokens, WithHashCost(bcrypt.MinCost))
}

func TestRegister(t *testing.T) {
	t.Run("success hashes password and normalizes email", func(t *testing.T) {
		var stored *domain.User
		repo := &mockRepo{
			createFn: func(_ context.Context, u *domain.User) (*domain.User, error) {
				stored = u
				out := *u
				out.ID = "user-1"
				out.CreatedAt = time.Now()
				return &out, nil
			},
		}

		user, err := newService(repo, nil).Register(context.Background(), port.RegisterInput{
			Name:     "  Alice  ",
			Email:    " Alice@Example.COM ",
			Password: "supersecret",
		})
		if err != nil {
			t.Fatalf("Register() error = %v", err)
		}
		if user.ID != "user-1" {
			t.Errorf("ID = %q, want user-1", user.ID)
		}
		if stored.Name != "Alice" {
			t.Errorf("stored name = %q, want trimmed %q", stored.Name, "Alice")
		}
		if stored.Email != "alice@example.com" {
			t.Errorf("stored email = %q, want normalized %q", stored.Email, "alice@example.com")
		}
		if stored.PasswordHash == "supersecret" || stored.PasswordHash == "" {
			t.Fatalf("password was not hashed: %q", stored.PasswordHash)
		}
		if bcrypt.CompareHashAndPassword([]byte(stored.PasswordHash), []byte("supersecret")) != nil {
			t.Error("stored hash does not verify against the original password")
		}
	})

	t.Run("propagates duplicate email from repository", func(t *testing.T) {
		repo := &mockRepo{
			createFn: func(context.Context, *domain.User) (*domain.User, error) {
				return nil, domain.ErrEmailAlreadyExists
			},
		}
		_, err := newService(repo, nil).Register(context.Background(), port.RegisterInput{
			Name: "Bob", Email: "bob@example.com", Password: "supersecret",
		})
		if !errors.Is(err, domain.ErrEmailAlreadyExists) {
			t.Fatalf("error = %v, want ErrEmailAlreadyExists", err)
		}
	})

	t.Run("validation failures never reach the repository", func(t *testing.T) {
		tests := []struct {
			name  string
			input port.RegisterInput
			field string
		}{
			{"empty name", port.RegisterInput{Email: "a@b.co", Password: "supersecret"}, "name"},
			{"missing email", port.RegisterInput{Name: "A", Password: "supersecret"}, "email"},
			{"malformed email", port.RegisterInput{Name: "A", Email: "not-an-email", Password: "supersecret"}, "email"},
			{"short password", port.RegisterInput{Name: "A", Email: "a@b.co", Password: "short"}, "password"},
			{"missing password", port.RegisterInput{Name: "A", Email: "a@b.co"}, "password"},
		}
		repo := &mockRepo{
			createFn: func(context.Context, *domain.User) (*domain.User, error) {
				t.Fatal("repository must not be called on invalid input")
				return nil, nil
			},
		}
		svc := newService(repo, nil)
		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				_, err := svc.Register(context.Background(), tc.input)
				var ve *domain.ValidationError
				if !errors.As(err, &ve) {
					t.Fatalf("error = %v, want *domain.ValidationError", err)
				}
				if ve.Field != tc.field {
					t.Errorf("failed field = %q, want %q", ve.Field, tc.field)
				}
			})
		}
	})
}

func TestLogin(t *testing.T) {
	hash, _ := bcrypt.GenerateFromPassword([]byte("correct-horse"), bcrypt.MinCost)
	alice := &domain.User{ID: "user-1", Name: "Alice", Email: "alice@example.com", PasswordHash: string(hash)}
	repoWithAlice := &mockRepo{
		getByEmailFn: func(_ context.Context, email string) (*domain.User, error) {
			if email == alice.Email {
				return alice, nil
			}
			return nil, domain.ErrUserNotFound
		},
	}

	t.Run("success returns token and user", func(t *testing.T) {
		wantExpiry := time.Now().Add(15 * time.Minute)
		tokens := &mockTokens{
			generateFn: func(userID, email string) (string, time.Time, error) {
				if userID != "user-1" || email != "alice@example.com" {
					t.Errorf("Generate(%q, %q): unexpected identity", userID, email)
				}
				return "signed-token", wantExpiry, nil
			},
		}
		result, err := newService(repoWithAlice, tokens).Login(context.Background(), "Alice@Example.com", "correct-horse")
		if err != nil {
			t.Fatalf("Login() error = %v", err)
		}
		if result.Token != "signed-token" {
			t.Errorf("token = %q, want signed-token", result.Token)
		}
		if !result.ExpiresAt.Equal(wantExpiry) {
			t.Errorf("expiresAt = %v, want %v", result.ExpiresAt, wantExpiry)
		}
		if result.User.ID != "user-1" {
			t.Errorf("user ID = %q, want user-1", result.User.ID)
		}
	})

	t.Run("unknown email and wrong password return the same error", func(t *testing.T) {
		svc := newService(repoWithAlice, &mockTokens{})
		for name, attempt := range map[string][2]string{
			"unknown email":  {"nobody@example.com", "correct-horse"},
			"wrong password": {"alice@example.com", "wrong"},
			"empty password": {"alice@example.com", ""},
		} {
			if _, err := svc.Login(context.Background(), attempt[0], attempt[1]); !errors.Is(err, domain.ErrInvalidCredentials) {
				t.Errorf("%s: error = %v, want ErrInvalidCredentials", name, err)
			}
		}
	})
}

func TestUpdate(t *testing.T) {
	t.Run("requires at least one field", func(t *testing.T) {
		_, err := newService(&mockRepo{}, nil).Update(context.Background(), "user-1", domain.UserUpdate{})
		if !domain.IsValidationError(err) {
			t.Fatalf("error = %v, want validation error", err)
		}
	})

	t.Run("rejects invalid email", func(t *testing.T) {
		bad := "not-an-email"
		_, err := newService(&mockRepo{}, nil).Update(context.Background(), "user-1", domain.UserUpdate{Email: &bad})
		if !domain.IsValidationError(err) {
			t.Fatalf("error = %v, want validation error", err)
		}
	})

	t.Run("trims name and normalizes email before persisting", func(t *testing.T) {
		name, email := "  New Name  ", " NEW@Example.com "
		repo := &mockRepo{
			updateFn: func(_ context.Context, id string, upd domain.UserUpdate) (*domain.User, error) {
				if *upd.Name != "New Name" {
					t.Errorf("name = %q, want trimmed", *upd.Name)
				}
				if *upd.Email != "new@example.com" {
					t.Errorf("email = %q, want normalized", *upd.Email)
				}
				return &domain.User{ID: id, Name: *upd.Name, Email: *upd.Email}, nil
			},
		}
		user, err := newService(repo, nil).Update(context.Background(), "user-1", domain.UserUpdate{Name: &name, Email: &email})
		if err != nil {
			t.Fatalf("Update() error = %v", err)
		}
		if user.Name != "New Name" {
			t.Errorf("returned name = %q", user.Name)
		}
	})
}

func TestGetListDelete(t *testing.T) {
	t.Run("GetByID passes through repository errors", func(t *testing.T) {
		repo := &mockRepo{
			getByIDFn: func(context.Context, string) (*domain.User, error) {
				return nil, domain.ErrUserNotFound
			},
		}
		if _, err := newService(repo, nil).GetByID(context.Background(), "missing"); !errors.Is(err, domain.ErrUserNotFound) {
			t.Fatalf("error = %v, want ErrUserNotFound", err)
		}
	})

	t.Run("List returns repository slice", func(t *testing.T) {
		repo := &mockRepo{
			listFn: func(context.Context) ([]domain.User, error) {
				return []domain.User{{ID: "1"}, {ID: "2"}}, nil
			},
		}
		users, err := newService(repo, nil).List(context.Background())
		if err != nil || len(users) != 2 {
			t.Fatalf("List() = %v, %v; want 2 users", users, err)
		}
	})

	t.Run("Delete passes through", func(t *testing.T) {
		called := false
		repo := &mockRepo{deleteFn: func(_ context.Context, id string) error {
			called = true
			if id != "user-1" {
				t.Errorf("id = %q, want user-1", id)
			}
			return nil
		}}
		if err := newService(repo, nil).Delete(context.Background(), "user-1"); err != nil {
			t.Fatalf("Delete() error = %v", err)
		}
		if !called {
			t.Error("repository Delete was not called")
		}
	})
}
