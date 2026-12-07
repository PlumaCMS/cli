package migrate

import (
	"strings"
	"testing"
)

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

func TestSettleBraces(t *testing.T) {
	header := `<?php
// the image
$bg = ( isset( $site_url ) ? $site_url : '' ) . 'assets/img/hero.png';
?><head><?php
if ( isset( $full ) && $full ) {
	echo "<style>.hero { height: 100vh; background: url($bg); }</style>";
} else {
	echo "<style>.hero { height: 400px; background: url($bg); }</style>";
}
?><?php if (ENV !== 'localhost') { ?><script>track()</script><?php } ?></head><body<?php echo (isset($full) && $full) ? ' class="big"' : ''; ?>>`
	got := string(settle([]byte(header), pageVariables([]byte("$full = true;"))))
	for _, want := range []string{"height: 100vh; background: url(assets/img/hero.png)", "<?php if (ENV !== 'localhost') { ?><script>track()</script><?php } ?>", `<body class="big">`} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in\n%s", want, got)
		}
	}
	if strings.Contains(got, "400px") {
		t.Errorf("the other branch was kept:\n%s", got)
	}
	got = string(settle([]byte(header), nil))
	if !strings.Contains(got, "height: 400px") || strings.Contains(got, "class=") {
		t.Errorf("without the variable:\n%s", got)
	}
	if loop := `<?php foreach ($a as $b) { echo $b; } ?>`; string(settle([]byte(loop), nil)) != loop {
		t.Error("a loop must leave the partial unchanged")
	}
}

func TestHeaderStyleAndBodyClass(t *testing.T) {
	header := []byte(`<style>.hero { background: url(assets/img/h.png) center; }</style><style></style><body class="a b-c 1x">`)
	if css := inlineStyles(header); css != ".hero { background: url(../img/h.png) center; }" {
		t.Errorf("css %q", css)
	}
	if got := bodyClass(header); got != "a b-c" {
		t.Errorf("body class %q", got)
	}
	if bodyClass([]byte("<body>")) != "" {
		t.Error("a body without a class has none")
	}
}
