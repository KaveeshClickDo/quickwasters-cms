package richtext

import "testing"

func TestFingerprint(t *testing.T) {
	post := `<!-- wp:paragraph --><p class="has-text-align-center">We clear <strong>sofas</strong>&nbsp;and beds.<br>London&#8217;s best.</p>
<figure class="wp-caption alignleft"><img src="/uploads/sofa.webp" alt="A sofa in our van" class="size-full"><figcaption>Loaded</figcaption></figure>
<p>See <a href="/prices/" rel="nofollow">our prices</a>.</p><iframe src="https://www.youtube.com/embed/x"></iframe>`
	same := map[string]string{
		"the editor's markup": `<p class="ql-align-center">We clear <b>sofas</b> and beds.</p><p>London’s best.</p>
<figure><img src="/uploads/sofa.webp" alt="A sofa in our van"><figcaption>Loaded</figcaption></figure>
<p>See <a href="/prices/" target="_blank">our prices</a>.</p><iframe class="ql-video" src="https://www.youtube.com/embed/x" frameborder="0"></iframe>`,
		"a link's rel": `<p>We clear sofas and beds.<br>London’s best.</p><img src="/uploads/sofa.webp" alt="A sofa in our van"><p>Loaded</p>
<p>See <a href="/prices/" rel="nofollow sponsored">our prices</a>.</p><iframe src="https://www.youtube.com/embed/x"></iframe>`,
		"a word in two styles": `<p>We clear so<em>fas</em> and beds. London’s best.</p><img src="/uploads/sofa.webp" alt="A sofa in our van"> Loaded
<p>See <a href="/prices/">our prices</a>.</p><iframe src="https://www.youtube.com/embed/x"></iframe>`,
	}
	for name, s := range same {
		if Fingerprint(s) != Fingerprint(post) {
			t.Errorf("%s changed the fingerprint:\n%s\n%s", name, Fingerprint(s), Fingerprint(post))
		}
	}
	changed := map[string]string{
		"a word": `<p>We clear sofas and tables.<br>London’s best.</p><img src="/uploads/sofa.webp" alt="A sofa in our van"><p>Loaded</p>
<p>See <a href="/prices/">our prices</a>.</p><iframe src="https://www.youtube.com/embed/x"></iframe>`,
		"two words joined": `<p>We clear sofasand beds.<br>London’s best.</p><img src="/uploads/sofa.webp" alt="A sofa in our van"><p>Loaded</p>
<p>See <a href="/prices/">our prices</a>.</p><iframe src="https://www.youtube.com/embed/x"></iframe>`,
		"a picture's alt text": `<p>We clear sofas and beds.<br>London’s best.</p><img src="/uploads/sofa.webp" alt="A sofa"><p>Loaded</p>
<p>See <a href="/prices/">our prices</a>.</p><iframe src="https://www.youtube.com/embed/x"></iframe>`,
		"a picture": `<p>We clear sofas and beds.<br>London’s best.</p><img src="/uploads/bed.webp" alt="A sofa in our van"><p>Loaded</p>
<p>See <a href="/prices/">our prices</a>.</p><iframe src="https://www.youtube.com/embed/x"></iframe>`,
		"a link's address": `<p>We clear sofas and beds.<br>London’s best.</p><img src="/uploads/sofa.webp" alt="A sofa in our van"><p>Loaded</p>
<p>See <a href="/quote-price/">our prices</a>.</p><iframe src="https://www.youtube.com/embed/x"></iframe>`,
		"a video": `<p>We clear sofas and beds.<br>London’s best.</p><img src="/uploads/sofa.webp" alt="A sofa in our van"><p>Loaded</p>
<p>See <a href="/prices/">our prices</a>.</p>`,
	}
	for name, s := range changed {
		if Fingerprint(s) == Fingerprint(post) {
			t.Errorf("%s didn't change the fingerprint: %s", name, Fingerprint(s))
		}
	}
	if got, want := Fingerprint(`<h2>Hi</h2><p>there  <b>you</b></p>`), "Hi there you"; got != want {
		t.Errorf("Fingerprint = %q, want %q", got, want)
	}
}
