package migrate

import "testing"

func TestSettle(t *testing.T) {
	hero := `<section class="hero<?php echo (!isset($full) || !$full) ? ' small' : ''; ?>">
<?php if (isset($full) && $full): ?>BIG <?php echo isset($title) ? $title : 'Default'; ?>
<?php else: ?>SMALL <?= htmlspecialchars($title ?? 'x') ?><?php if (isset($text) && !empty($text)): ?>[<?php echo $text; ?>]<?php endif; ?>
<?php endif; ?></section>`
	for _, c := range []struct {
		src  string
		vars map[string]any
		want string
	}{
		{"$full = false; $title = 'About'; $text = 'Hi';", nil, "<section class=\"hero small\">\nSMALL About[Hi]</section>"},
		{"$full = true;", nil, "<section class=\"hero\">\nBIG Default</section>"},
		{"$full = true; $title = 'Home';", nil, "<section class=\"hero\">\nBIG Home</section>"},
	} {
		got := string(settle([]byte(hero), pageVariables([]byte(c.src))))
		if got != c.want {
			t.Errorf("%s\n got %q\nwant %q", c.src, got, c.want)
		}
	}
	unsupported := `<?php foreach ($x as $y): ?>a<?php endforeach; ?><?php if (strlen($t) > 2): ?>b<?php endif; ?>`
	if got := string(settle([]byte(unsupported), nil)); got != unsupported {
		t.Errorf("unsupported PHP must be left alone: %q", got)
	}
}
