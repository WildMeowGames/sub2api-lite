package repository

import (
	"context"
	"strings"
	"unicode"

	entsql "entgo.io/ent/dialect/sql"
	dbent "github.com/Wei-Shaw/sub2api/ent"
	dbaccount "github.com/Wei-Shaw/sub2api/ent/account"
	"github.com/mozillazg/go-pinyin"
	"golang.org/x/text/unicode/norm"
)

func matchesAccountName(words []string, name, email string) bool {
	name = strings.ToLower(norm.NFKC.String(name))
	email = strings.ToLower(email)
	var full, initials strings.Builder
	if strings.IndexFunc(name, func(r rune) bool { return unicode.Is(unicode.Han, r) }) >= 0 {
		args := pinyin.NewArgs()
		for _, r := range name {
			if unicode.IsSpace(r) {
				continue
			}
			if syllables := pinyin.SinglePinyin(r, args); len(syllables) > 0 && syllables[0] != "" {
				full.WriteString(syllables[0])
				initials.WriteByte(syllables[0][0])
			} else {
				full.WriteRune(r)
				initials.WriteRune(r)
			}
		}
	}
	for _, term := range words {
		if !strings.Contains(name, term) && !strings.Contains(email, term) &&
			!strings.Contains(full.String(), term) && !strings.Contains(initials.String(), term) {
			return false
		}
	}
	return true
}

// Apply the same filter to counts, pages and bulk selection. Project only
// the displayed identity, never entire credential or metadata blobs.
func filterAccountNames(ctx context.Context, q *dbent.AccountQuery, search string) error {
	words := strings.Fields(strings.ToLower(norm.NFKC.String(search)))
	if len(words) == 0 {
		return nil
	}
	var identities []struct {
		ID    int64
		Name  string
		Email string
	}
	err := q.Clone().Select(dbaccount.FieldID, dbaccount.FieldName).Aggregate(func(s *entsql.Selector) string {
		extra, creds := s.C(dbaccount.FieldExtra), s.C(dbaccount.FieldCredentials)
		return "COALESCE(NULLIF(" + extra + "->>'email_address',''),NULLIF(" + extra + "->>'email','')," + creds + "->>'email','') AS email"
	}).Scan(ctx, &identities)
	if err != nil {
		return err
	}
	ids := make([]int64, 0)
	for _, identity := range identities {
		if matchesAccountName(words, identity.Name, identity.Email) {
			ids = append(ids, identity.ID)
		}
	}
	q.Where(dbaccount.IDIn(ids...))
	return nil
}
