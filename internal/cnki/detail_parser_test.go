package cnki

import "testing"

func TestParseDetailHTMLSupportsWxTitleLayout(t *testing.T) {
	t.Parallel()

	html := `<div class="wx-tit">
  <h1>论文标题</h1>
  <h3 class="author"><a>作者甲</a><a>作者乙</a></h3>
  <h3 class="orgn"><a>机构甲</a></h3>
</div>
<div class="top-tip"><a>中国电机工程学报</a><span class="year">2025年第01期</span></div>
<div id="ChDivSummary"> 摘要 A </div>
<p class="keywords"><a>关键词A；</a><a>关键词B</a></p>
<p>DOI：10.1/test 分类号：TM76</p>
<span id="annotationcount">5</span>`

	d := parseDetailHTML(html)

	if d.Title != "论文标题" || d.Source != "中国电机工程学报" || d.Issue != "2025年第01期" {
		t.Fatalf("basic detail = %#v", d)
	}
	if len(d.Authors) != 2 || d.Authors[0] != "作者甲" {
		t.Fatalf("authors = %#v", d.Authors)
	}
	if d.DOI != "10.1/test" || d.CLC != "TM76" || d.Year != 2025 {
		t.Fatalf("metadata = %#v", d)
	}
}

func TestParseDetailHTMLSupportsKCMS2026Layout(t *testing.T) {
	t.Parallel()
	html := `<div class="wx-tit">
  <h1>研究标题<span id="corr-video">附视频</span></h1>
  <h3 class="author" id="authorpart"><a>作者甲</a><sup>1,2</sup><a>作者乙</a></h3>
  <h3 class="author"><a href="/kcms2/organ/detail">研究单位</a></h3>
</div>
<div class="top-tip"><a class="publication-name">学术期刊 .</a><a>2017 ,40 (06)</a><span>: 1229-1251</span><a href="/navi">查看该刊数据库收录来源</a></div>
<p>unclosed paragraph before stats
<!-- <p class="stats-item quote"><span class="num">999</span></p> -->
<p class="stats-item quote"><span class="stats-sprites cf-num"></span><span class="num" >10565</span></p>
<p class="stats-item download"><span class="stats-sprites dfr-num"></span><span class="num" >206930</span></p>
<div id="ChDivSummary">摘要正文</div>`

	d := parseDetailHTML(html)
	if d.Title != "研究标题" {
		t.Fatalf("title = %q", d.Title)
	}
	if len(d.Authors) != 2 || d.Authors[0] != "作者甲" || d.Authors[1] != "作者乙" {
		t.Fatalf("authors = %#v", d.Authors)
	}
	if len(d.Institutions) != 1 || d.Institutions[0] != "研究单位" {
		t.Fatalf("institutions = %#v", d.Institutions)
	}
	if d.Source != "学术期刊" || d.Year != 2017 || d.Volume != "40" || d.Issue != "06" || d.Pages != "1229-1251" {
		t.Fatalf("publication metadata = source %q year %d volume %q issue %q pages %q", d.Source, d.Year, d.Volume, d.Issue, d.Pages)
	}
	if d.Cited != 10565 || d.Downloads != 206930 || d.Abstract != "摘要正文" {
		t.Fatalf("metrics/abstract = %#v", d)
	}
}

func TestParseDetailHTMLReadsCitationMetaFields(t *testing.T) {
	t.Parallel()

	html := `<!doctype html>
<html><head>
<title>东岳论丛</title>
<meta name="citation_title" content="Why China attaches so much importance to modernization">
<meta name="citation_author" content="Wu Zhongmin">
<meta name="citation_publication_date" content="2025-08-26">
<meta name="citation_journal_title" content="东岳论丛">
<meta name="citation_doi" content="10.15981/j.cnki.dongyueluncong.2025.08.020">
<meta name="citation_volume" content="v.46">
<meta name="citation_issue" content="08">
<meta name="citation_firstpage" content="5">
<meta name="citation_lastpage" content="14+191">
</head><body></body></html>`

	d := parseDetailHTML(html)

	if d.Title != "Why China attaches so much importance to modernization" {
		t.Fatalf("title = %q", d.Title)
	}
	if len(d.Authors) != 1 || d.Authors[0] != "Wu Zhongmin" {
		t.Fatalf("authors = %#v", d.Authors)
	}
	if d.Source != "东岳论丛" || d.Year != 2025 {
		t.Fatalf("source/year = %q/%d", d.Source, d.Year)
	}
	if d.Volume != "46" || d.Issue != "08" || d.Pages != "5-14+191" {
		t.Fatalf("volume/issue/pages = %q/%q/%q", d.Volume, d.Issue, d.Pages)
	}
	if d.DOI != "10.15981/j.cnki.dongyueluncong.2025.08.020" {
		t.Fatalf("doi = %q", d.DOI)
	}
}

func TestParseDetailHTMLPrefersCitationMetaOverPageChrome(t *testing.T) {
	t.Parallel()

	html := `<!doctype html>
<html><head>
<title>东岳论丛</title>
<meta name="citation_title" content="Why China attaches so much importance to modernization">
<meta name="citation_author" content="Wu Zhongmin">
<meta name="citation_publication_date" content="2025-08-26">
<meta name="citation_journal_title" content="东岳论丛">
<meta name="citation_doi" content="10.15981/j.cnki.dongyueluncong.2025.08.020">
<meta name="citation_volume" content="v.46">
<meta name="citation_issue" content="08">
<meta name="citation_firstpage" content="5">
<meta name="citation_lastpage" content="14+191">
</head><body>
<table><tr><td>DOI</td><td>复制</td></tr></table>
</body></html>`

	d := parseDetailHTML(html)

	if d.Title != "Why China attaches so much importance to modernization" {
		t.Fatalf("title = %q", d.Title)
	}
	if d.DOI != "10.15981/j.cnki.dongyueluncong.2025.08.020" {
		t.Fatalf("doi = %q", d.DOI)
	}
}

func TestParseQuoteAPIURLFromJournalPortalPage(t *testing.T) {
	t.Parallel()

	html := `<script>
function quoteDownChineseAndEnglish(contentId){
  $.ajax({
    url: 'https://dylc.cbpt.cnki.net/portal/journal/portal//journal/api/getChineseEnglishQuotePaperFormat?paperId='+contentId,
    type: "GET"
  });
}
</script>
<a onclick="quoteDown('0f4e896487162b992c872f99b339e944')">引用</a>`

	got := quoteAPIURLFromDetailHTML(html)
	want := "https://dylc.cbpt.cnki.net/portal/journal/portal//journal/api/getChineseEnglishQuotePaperFormat?paperId=0f4e896487162b992c872f99b339e944"
	if got != want {
		t.Fatalf("quote api url:\nwant: %s\n got: %s", want, got)
	}
}
