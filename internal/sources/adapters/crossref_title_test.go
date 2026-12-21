package adapters

import "testing"

// Inline markup joins the text around it (CO<sub>2</sub> is "CO2"); block
// markup separates it. Text in angle brackets that is not markup stays.
func TestCrossrefTitleKeepsWordsWholeAndLiteralBrackets(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{"CO<sub>2</sub> capture", "CO2 capture"},
		{"H&lt;sub&gt;2&lt;/sub&gt;O splitting", "H2O splitting"},
		{"&lt;p&gt;Title here&lt;/p&gt;&lt;p&gt;Second part&lt;/p&gt;", "Title here Second part"},
		{"First line<br/>second line", "First line second line"},
		{`<span class="small-caps">A</span>B testing`, "AB testing"},
		{"<jats:italic>In vivo</jats:italic> study", "In vivo study"},
		{"<mml:math><mml:mi>α</mml:mi></mml:math>-decay rates", "α-decay rates"},
		{"Effect of <i>p</i> &lt; 0.05", "Effect of p < 0.05"},
		// Crossref face markup and MathML that an earlier allowlist missed.
		{"CO&lt;inf&gt;2&lt;/inf&gt; capture", "CO2 capture"},
		{"The &lt;ovl&gt;x&lt;/ovl&gt; mean", "The x mean"},
		{"A <strike>bad</strike>good idea", "A badgood idea"},
		{"Main title<subtitle>A subtitle</subtitle>", "Main title A subtitle"},
		{"Limit <munder><mi>x</mi></munder> and <mover><mi>y</mi></mover>", "Limit x and y"},
		{`E = <mml:annotation-xml encoding="x">mc2</mml:annotation-xml>`, "E = mc2"},
		{`See <jats:ext-link ext-link-type="uri">the site</jats:ext-link>`, "See the site"},
		{`Result<xref ref-type="fn">1</xref>`, "Result1"},
		{"<th>Head</th><td>Cell</td>", "Head Cell"},
		{"Generic Vec&lt;T&gt; containers", "Generic Vec<T> containers"},
		{"The &amp;lt;canvas&amp;gt; element", "The <canvas> element"},
		{"When a&lt;b and c&gt;d", "When a<b and c>d"},
	} {
		if got := crossrefTitle(tc.in); got != tc.want {
			t.Errorf("crossrefTitle(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}
