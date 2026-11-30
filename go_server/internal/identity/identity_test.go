package identity_test

import (
	"testing"

	"comics/internal/identity"

	"github.com/google/go-cmp/cmp"
)

func TestNovelAndSeriesIdentityKeysDiffer(t *testing.T) {
	title := "A mercenary's rebirth among nobles"
	comicKey := identity.BuildIdentityKey(title, 3)
	novelKey := identity.BuildIdentityKey(title, identity.NovelType)

	if comicKey == novelKey {
		t.Fatalf("expected different keys for comic vs novel")
	}
	if comicKey != "series:mercenarysrebirthamongnobles" {
		t.Fatalf("unexpected comic key: %q", comicKey)
	}
	if novelKey != "novel:mercenarysrebirthamongnobles" {
		t.Fatalf("unexpected novel key: %q", novelKey)
	}
}

func TestNormalizeTitleVariantsUsesSentenceCase(t *testing.T) {
	titles := identity.NormalizeTitleVariants(
		[]string{"THE WORLD'S BEST ENGINEER", "the world's best engineer"},
		3,
	)
	if len(titles) != 1 || titles[0] != "The world's best engineer" {
		t.Fatalf("unexpected titles: %#v", titles)
	}
}

func TestTitlesArePrefixMatchTruncatedScrape(t *testing.T) {
	short := "The strongest assassin gets transferr"
	long := "The strongest assassin gets transferred to another world with his whole class"
	if !identity.TitlesArePrefixMatch(short, long) {
		t.Fatal("expected truncated title to prefix-match full title")
	}
}

func TestTitlesMatchBySignificantTokensReorderedTitles(t *testing.T) {
	a := "Return of the frozen player"
	b := "The frozen player returns"
	if !identity.TitlesMatchBySignificantTokens(a, b) {
		t.Fatal("expected reordered frozen player titles to match")
	}
}

func TestTitlesMatchBySignificantTokensDoesNotMergeDistinctPrinceTitles(t *testing.T) {
	a := "I became the rogue first prince"
	b := "I became the first prince: legend of sword's song"
	if identity.TitlesMatchBySignificantTokens(a, b) {
		t.Fatal("expected distinct prince titles not to token-match")
	}
}

func TestTitlesMatchBySignificantTokensSingleWordNeedsSingleWord(t *testing.T) {
	unrelated := []string{
		"Defective reincarnator becomes the ultimate teacher",
		"The demon lord who returned after 3000 years ~ the strongest reincarnator aims for world domination ~",
		"The invincible summoner who crawled up from level 1: i'll beat all the reincarnators in the secret dungeon",
		"The reincarnator who repaired junk in the lower slums",
	}
	for _, other := range unrelated {
		if identity.TitlesMatchBySignificantTokens("Reincarnator", other) {
			t.Fatalf("one-word title must not token-match %q", other)
		}
		if identity.TitlesMatchBySignificantTokens(other, "Reincarnator") {
			t.Fatalf("one-word title must not token-match %q (reversed)", other)
		}
	}
	if !identity.TitlesMatchBySignificantTokens("Executioner", "The executioner") {
		t.Fatal("article variants of a one-word title should still match")
	}
}

func TestTitlesArePrefixMatchRejectsShortUnqualifiedPrefix(t *testing.T) {
	for _, other := range []string{
		"Reincarnator's journey to immortality",
		"Reincarnator's stream",
		"The reincarnator masters the axe",
	} {
		if identity.TitlesArePrefixMatch("Reincarnator", other) {
			t.Fatalf("short title must not prefix-match %q", other)
		}
	}
}

func TestTitlesArePrefixMatchKeepsPublisherQualifierVariants(t *testing.T) {
	if !identity.TitlesArePrefixMatch("Reincarnator (manhwa)", "Reincarnator") {
		t.Fatal("parenthetical qualifier should keep matching the base title")
	}
	if !identity.TitlesArePrefixMatch("Reincarnator", "Reincarnator (alla)") {
		t.Fatal("base title should match its qualified variant")
	}
	if !identity.TitlesArePrefixMatch("Executioner", "The executioner") {
		t.Fatal("identical keys must match")
	}
	for _, pair := range [][2]string{
		{"Pick me up!", "Pick me up ( infinite gacha )"},
		{"Estio", "Estio [all chapters]"},
		{"Morpheus", "Morpheus [full ver.]"},
	} {
		if !identity.TitlesArePrefixMatch(pair[0], pair[1]) {
			t.Fatalf("%q should match its bracketed variant %q", pair[0], pair[1])
		}
	}
	if identity.TitlesArePrefixMatch("Reincarnator", "Reincarnator (manhwa) stream of fire") {
		t.Fatal("text after the bracket is not a qualifier-only variant")
	}
}

func TestBuildIdentityKeyFromTitles(t *testing.T) {
	key := identity.BuildIdentityKeyFromTitles(
		[]string{"The duke's daughter tames the beast"},
		3,
	)
	if key != "series:dukesdaughtertamesthebeast" {
		t.Fatalf("unexpected key: %q", key)
	}
}

func TestDiscoveryKeyUnifiesLeadingArticle(t *testing.T) {
	if identity.DiscoveryKey("The executioner", 3) != identity.DiscoveryKey("Executioner", 3) {
		t.Fatal("expected article-insensitive discovery keys")
	}
}

func TestTitleMatchKeyUsesUnicodeOnlyWhenASCIIKeyIsEmpty(t *testing.T) {
	tests := map[string]string{
		"The executioner": "executioner",
		"Café terrace":    "cafterrace",
		"菜鳥白魔法師塞西爾本非我愛": "菜鳥白魔法師塞西爾本非我愛",
		"イジめてごっこ。":      "イジめてごっこ",
	}
	for title, want := range tests {
		if got := identity.TitleMatchKey(title); got != want {
			t.Fatalf("TitleMatchKey(%q) = %q, want %q", title, got, want)
		}
	}
}

func TestDiscoveryTitleKeyPairsForTitlesPreservesScope(t *testing.T) {
	got := identity.DiscoveryTitleKeyPairsForTitles(
		[]string{"The executioner", "Executioner", "菜鳥白魔法師"},
		3,
	)
	want := []identity.ScopedTitleKey{
		{Scope: "series", TitleKey: "executioner"},
		{Scope: "series", TitleKey: "菜鳥白魔法師"},
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Fatalf("scoped keys mismatch (-want +got):\n%s", diff)
	}
}
