package utils

import (
	"reflect"
	"testing"
)

func TestLinkTargetsAreNotFormatted(t *testing.T) {
	const url = "http://a.org/x__y__z"
	const all = "http://a.org/a__b__''c''/'''d'''/^e^/,,f,,/g::h/~~i~~/**j**/k//l/!m?n==o"
	for name, tc := range map[string]struct{ in, want string }{
		"bare":                {url, url},
		"bare, all markup":    {"see " + all + " now", "see " + all + " now"},
		"label":               {"[" + url + " label]", "[label](" + url + ")"},
		"label, all markup":   {"[" + all + " label]", "[label](" + all + ")"},
		"no label":            {"[" + url + "]", "[" + url + "]"},
		"double brackets":     {"[[" + all + "|label]]", "[label](" + all + ")"},
		"double, no label":    {"[[" + url + "]]", "[" + url + "](" + url + ")"},
		"mailto":              {"mailto:a__b__c@x.org [mailto:a__b__c@x.org m]", "mailto:a__b__c@x.org [mailto:a__b__c@x.org m]"},
		"mailto, double":      {"[[mailto:a__b__c@x.org|m]]", "[m](mailto:a__b__c@x.org)"},
		"other schemes":       {"ftp://a.org/__x__/y", "ftp://a.org/__x__/y"},
		"wiki":                {"[wiki:a__b__c label] wiki:a__b__c", "[label](a__b__c.md) wiki:a__b__c"},
		"wiki, quoted":        {`[wiki:"a __b__ c" label] wiki:"a __b__ c"`, `[label](<a __b__ c.md>) wiki:"a __b__ c"`},
		"wiki, double":        {"[[wiki:a__b__c|label]] [[a__b__c]]", "[label](a__b__c.md) [a__b__c](a__b__c.md)"},
		"wiki, double colon":  {"[wiki:A::B label]", "[label](<A::B.md>)"},
		"page section":        {"[[Page#a__b__c|label]]", "[label](<Page.md#a__b__c>)"},
		"source":              {"source:trunk/__init__.py [source:trunk/__init__.py l]", "source:trunk/__init__.py [source:trunk/__init__.py l]"},
		"attachment":          {"attachment:a__b__c.png [attachment:a__b__c.png l]", "attachment:a__b__c.png [attachment:a__b__c.png l]"},
		"attachment, quoted":  {`attachment:"a __b__ c.png"`, `attachment:"a __b__ c.png"`},
		"attachment, double":  {"[[attachment:a__b__c.png|l]]", "[attachment:a__b__c.png l]"},
		"image":               {"[[Image(a__b__c.png, 400px)]]", "[[Image(a__b__c.png, 400px)]]"},
		"escaped":             {"!" + url, "!" + url},
		"table":               {"||" + url + "||[" + url + " l]||", "| " + url + " | [l](" + url + ") |\n| --- | --- |"},
		"table, pipe":         {"|| http://a.org/x|y__z__a ||", "| http://a.org/x\\|y__z__a |\n| --- |"},
		"heading":             {"== " + url + " ==", "## " + url},
		"heading, equals":     {"= http://a.org/?q= =", "# http://a.org/?q="},
		"list":                {" * " + url, "* " + url},
		"definition":          {" " + url + ":: text", url + "\n: text"},
		"punctuation":         {"(" + url + "), " + url + ".", "(" + url + "), " + url + "."},
		"line break":          {"http://a.org[[BR]]__b__", "http://a.org  \n<u>b</u>"},
		"code after":          {url + " `a__b__`", url + " `a__b__`"},
		"bold url":            {"'''http://a.org'''", "**http://a.org**"},
		"bold link":           {"'''[http://a.org label]'''", "**[label](http://a.org)**"},
		"italic text":         {"''see http://a.org''", "*see http://a.org*"},
		"underlined url":      {"__" + url + "__", "<u>" + url + "</u>"},
		"superscript url":     {"^http://a.org/x^ ,,http://a.org/x,y,,", "<sup>http://a.org/x</sup> <sub>http://a.org/x,y</sub>"},
		"markup around":       {"__a__ " + url + " __b__", "<u>a</u> " + url + " <u>b</u>"},
		"formatted label":     {"[http://a.org '''b''' __u__]", "[**b** <u>u</u>](http://a.org)"},
		"formatted, double":   {"[[http://a.org|'''b''']]", "[**b**](http://a.org)"},
		"url as label":        {"'''[http://a.org " + url + "]'''s", "**[" + url + "](http://a.org)**s"},
		"no link":             {"Note:__a__ x:''b''", "Note:<u>a</u> x:*b*"},
		"markup in first pos": {"attachment:__a__", "attachment:<u>a</u>"},
	} {
		t.Run(name, func(t *testing.T) {
			if got := TracToMarkdown(tc.in); got != tc.want {
				t.Errorf("got  %q\nwant %q", got, tc.want)
			}
		})
	}
}

func TestWarningsNameWholeTargets(t *testing.T) {
	_, got := ConvertTracToMarkdown("[[My_Macro(a__b__c, d=e)]] [[source:a__b__c|x]] [[TOC(A__b__c)]] [[PageOutline(2-3,a__b)]]")
	want := []string{
		"[[My_Macro(a__b__c, d=e)]] kept: this Trac macro has no Markdown form",
		"[[TOC(A__b__c)]] kept: GitLab's table of contents cannot list other pages",
		"[[PageOutline(2-3,a__b)]] options dropped: GitLab's table of contents takes none",
		"source:a__b__c kept: " + NoLinkForm,
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %q\nwant %q", got, want)
	}
}

func TestEmailAddressesAreNotFormatted(t *testing.T) {
	const mail = "a__b__c@x.org"
	for name, tc := range map[string]struct{ in, want string }{
		"bare":                {"mail " + mail + " now", "mail " + mail + " now"},
		"all markup":          {"a__b__c''d''e'''f'''@x__y__z.org", "a__b__c''d''e'''f'''@x__y__z.org"},
		"starts with _":       {"_a__b__c@x.org", "_a__b__c@x.org"},
		"two":                 {mail + ", " + mail, mail + ", " + mail},
		"escaped":             {"!" + mail, "!" + mail},
		"angle brackets":      {"<" + mail + "> <a__b@x.org>", "<" + mail + "> <a__b@x.org>"},
		"parentheses":         {"(" + mail + ")", "(" + mail + ")"},
		"punctuation":         {mail + ". " + mail + "? " + mail + ": x", mail + ". " + mail + "? " + mail + ": x"},
		"quotes":              {"'" + mail + "'", "'" + mail + "'"},
		"link label":          {"[http://a.org " + mail + "]", "[" + mail + "](http://a.org)"},
		"double, label":       {"[[http://a.org|" + mail + "]]", "[" + mail + "](http://a.org)"},
		"table":               {"||" + mail + "||'''" + mail + "'''||", "| " + mail + " | **" + mail + "** |\n| --- | --- |"},
		"heading":             {"== " + mail + " ==", "## " + mail},
		"list":                {" * " + mail, "* " + mail},
		"definition":          {" " + mail + ":: text", mail + "\n: text"},
		"line break":          {mail + "[[BR]]__b__", mail + "  \n<u>b</u>"},
		"bold":                {"'''a@x.org''' '''" + mail + "'''", "**a@x.org** **" + mail + "**"},
		"bold italic":         {"'''''" + mail + "'''''", "***" + mail + "***"},
		"italic text":         {"''mail " + mail + "''", "*mail " + mail + "*"},
		"underlined":          {"__a@x.org__ __" + mail + "__", "<u>a@x.org</u> <u>" + mail + "</u>"},
		"bold underlined":     {"'''__" + mail + "__'''", "**<u>" + mail + "</u>**"},
		"superscript":         {"^" + mail + "^ ,," + mail + ",,", "<sup>" + mail + "</sup> <sub>" + mail + "</sub>"},
		"markup around":       {"__a__ " + mail + " __b__", "<u>a</u> " + mail + " <u>b</u>"},
		"markup after":        {mail + "''b''", mail + "*b*"},
		"url with a user":     {"ssh://a__b__c@x.org/d__e__f", "ssh://a__b__c@x.org/d__e__f"},
		"user":                {"@user __b__@user", "@user <u>b</u>@user"},
		"no top-level domain": {"foo@bar a__b__c@bar", "foo@bar a<u>b</u>c@bar"},
		"revision":            {"source:trunk/x@12 log:trunk@1:3", "source:trunk/x@12 log:trunk@1:3"},
		"decorator":           {"@__init__ @a.__b__", "@<u>init</u> @a.<u>b</u>"},
		"no name":             {"__@x.org__ ''@x.org''", "<u>@x.org</u> *@x.org*"},
		"not ASCII":           {"é__b__@x.org", "é__b__@x.org"},
	} {
		t.Run(name, func(t *testing.T) {
			if got := TracToMarkdown(tc.in); got != tc.want {
				t.Errorf("got  %q\nwant %q", got, tc.want)
			}
		})
	}
}
