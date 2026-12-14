package cnki

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/ExquisiteCore/cnki-search/internal/model"
)

func TestHTTPClientSearchPostsBriefGridAndParsesRows(t *testing.T) {
	t.Parallel()

	var gridCalls int
	var sawWarm bool
	var sawStarter bool
	var sawNextTurnpage bool

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/":
			sawWarm = true
			w.WriteHeader(http.StatusOK)
		case "/starter":
			sawStarter = true
			if r.URL.Query().Get("kw") != "深度学习" || r.URL.Query().Get("fd") != "SU" {
				t.Fatalf("starter query = %s", r.URL.RawQuery)
			}
			w.WriteHeader(http.StatusOK)
		case "/kns8s/defaultresult/index":
			if r.URL.Query().Get("kw") != "深度学习" {
				t.Fatalf("warm query kw = %q", r.URL.Query().Get("kw"))
			}
			w.WriteHeader(http.StatusOK)
		case "/kns8s/brief/grid":
			gridCalls++
			if r.Method != http.MethodPost {
				t.Fatalf("brief/grid method = %s", r.Method)
			}
			if got := r.Header.Get("X-Requested-With"); got != "XMLHttpRequest" {
				t.Fatalf("X-Requested-With = %q", got)
			}
			if err := r.ParseForm(); err != nil {
				t.Fatal(err)
			}
			assertFormHas(t, r.Form, "QueryJson")
			assertFormHas(t, r.Form, "pageSize")
			assertFormHas(t, r.Form, "CurPage")
			if got := r.Form.Get("pageSize"); got != "10" {
				t.Fatalf("pageSize = %q, want 10 for size 2", got)
			}
			if got := r.Form.Get("sortField"); got != "PT" {
				t.Fatalf("first page sortField = %q, want PT", got)
			}
			if got := r.Form.Get("sortType"); got != "desc" {
				t.Fatalf("first page sortType = %q, want desc", got)
			}

			var query struct {
				Resource   string `json:"Resource"`
				Classid    string `json:"Classid"`
				KuaKuCode  string `json:"KuaKuCode"`
				SearchType int    `json:"SearchType"`
				SearchFrom int    `json:"SearchFrom"`
				QNode      struct {
					QGroup []struct {
						Items []struct {
							Field string `json:"Field"`
							Value string `json:"Value"`
						} `json:"Items"`
					} `json:"QGroup"`
				} `json:"QNode"`
			}
			if err := json.Unmarshal([]byte(r.Form.Get("QueryJson")), &query); err != nil {
				t.Fatalf("QueryJson is invalid JSON: %v\n%s", err, r.Form.Get("QueryJson"))
			}
			if query.Resource != "CROSSDB" || query.Classid != "WD0FTY92" {
				t.Fatalf("unexpected query scope: resource=%q classid=%q", query.Resource, query.Classid)
			}
			if query.KuaKuCode == "" || query.SearchType != 2 {
				t.Fatalf("unexpected query mode: kuaku=%q searchType=%d", query.KuaKuCode, query.SearchType)
			}
			if len(query.QNode.QGroup) == 0 || len(query.QNode.QGroup[0].Items) == 0 {
				t.Fatalf("query JSON did not contain the keyword condition: %#v", query.QNode)
			}
			item := query.QNode.QGroup[0].Items[0]
			if item.Field != "SU" || item.Value != "深度学习" {
				t.Fatalf("query item = field %q value %q", item.Field, item.Value)
			}

			switch gridCalls {
			case 1:
				if query.SearchFrom != 1 {
					t.Fatalf("first SearchFrom = %d", query.SearchFrom)
				}
				writeHTML(w, searchGridHTML("turn-token", "2",
					rowHTML(1, "题名一", "/kcms2/article/abstract?v=one", "张三", "软件学报", "2024-03", "15", "120", "期刊"),
				))
			case 2:
				if query.SearchFrom != 4 {
					t.Fatalf("next SearchFrom = %d", query.SearchFrom)
				}
				if r.Form.Get("turnpage") != "turn-token" {
					t.Fatalf("turnpage = %q", r.Form.Get("turnpage"))
				}
				sawNextTurnpage = true
				writeHTML(w, searchGridHTML("", "2",
					rowHTML(2, "题名二", "https://kns.cnki.net/kcms2/article/abstract?v=two", "李四; 王五", "计算机学报", "2023", "6", "80", "期刊"),
				))
			default:
				t.Fatalf("unexpected grid call %d", gridCalls)
			}
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	client := NewClient(ClientOptions{
		BaseURL:    srv.URL,
		HTTPClient: srv.Client(),
	})
	result, err := client.Search(context.Background(), model.Query{
		Q:     "深度学习",
		Field: "topic",
		Sort:  "date",
		Size:  2,
	})
	if err != nil {
		t.Fatalf("Search returned error: %v", err)
	}
	if !sawWarm || sawStarter {
		t.Fatalf("unexpected session warmup flow: home=%v starter=%v", sawWarm, sawStarter)
	}
	if !sawNextTurnpage {
		t.Fatal("client did not forward turnpage token to the next request")
	}
	if result.TotalHits != 1234 || result.Fetched != 2 {
		t.Fatalf("result counts = total %d fetched %d", result.TotalHits, result.Fetched)
	}
	if got := result.Results[0]; got.Seq != 1 || got.Title != "题名一" || got.URL != srv.URL+"/kcms2/article/abstract?v=one" || got.Year != 2024 || got.Cited != 15 || got.Downloads != 120 {
		t.Fatalf("first paper parsed incorrectly: %#v", got)
	}
	if got := strings.Join(result.Results[1].Authors, ","); got != "李四,王五" {
		t.Fatalf("authors = %q", got)
	}
}

func TestHTTPClientSearchWithCitationsEnrichesRowsFromDetailPages(t *testing.T) {
	t.Parallel()

	var detailCalls int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/", "/starter", "/kns8s/defaultresult/index":
			w.WriteHeader(http.StatusOK)
		case "/kns8s/brief/grid":
			writeHTML(w, searchGridHTML("", "1",
				rowHTML(1, "中国为什么如此重视现代化", "/kcms2/article/abstract?v=one", "吴忠民", "东岳论丛", "2025", "0", "0", "期刊"),
			))
		case "/kcms2/article/abstract":
			detailCalls++
			writeHTML(w, `<!doctype html>
<html><head>
<meta name="citation_title" content="中国为什么如此重视现代化">
<meta name="citation_author" content="吴忠民">
<meta name="citation_publication_date" content="2025-08-26">
<meta name="citation_journal_title" content="东岳论丛">
<meta name="citation_doi" content="10.15981/j.cnki.dongyueluncong.2025.08.020">
<meta name="citation_volume" content="v.46">
<meta name="citation_issue" content="08">
<meta name="citation_firstpage" content="5">
<meta name="citation_lastpage" content="14+191">
</head><body></body></html>`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	client := NewClient(ClientOptions{
		BaseURL:    srv.URL,
		HTTPClient: srv.Client(),
	})
	result, err := client.Search(context.Background(), model.Query{
		Q:     "现代化",
		Field: "topic",
		Sort:  "relevance",
		Size:  1,
	}, SearchOptions{EnrichCitations: true})
	if err != nil {
		t.Fatalf("Search returned error: %v", err)
	}

	if detailCalls != 1 {
		t.Fatalf("detail calls = %d, want 1", detailCalls)
	}
	p := result.Results[0]
	if p.Volume != "46" || p.Issue != "08" || p.Pages != "5-14+191" {
		t.Fatalf("volume/issue/pages = %q/%q/%q", p.Volume, p.Issue, p.Pages)
	}
	if p.DOI != "10.15981/j.cnki.dongyueluncong.2025.08.020" {
		t.Fatalf("doi = %q", p.DOI)
	}
}

func TestHTTPClientSearchWithCitationsUsesExportCitationBeforeDetail(t *testing.T) {
	t.Parallel()

	const officialCitation = "[1]丛海勇,刘家旭,刘培启.数智赋能储能材料与器件课程体系建设探索[J].大学化学,2026."
	var exportCalls int
	var detailCalls int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/", "/starter", "/kns8s/defaultresult/index":
			w.WriteHeader(http.StatusOK)
		case "/kns8s/brief/grid":
			writeHTML(w, searchGridHTML("", "1",
				rowHTMLWithExport(1, "数智赋能储能材料与器件课程体系建设探索", "/kcms2/article/abstract?v=one", "丛海勇; 刘家旭; 刘培启", "大学化学", "2026-05-29 17:35", "0", "0", "期刊", "CAPJ", "DXHX20260528005", "export-token-1"),
			))
		case "/dm8/api/ShowExport":
			exportCalls++
			if err := r.ParseForm(); err != nil {
				t.Fatal(err)
			}
			if r.Form.Get("DisplayMode") != "GBTREFER" ||
				r.Form.Get("FileName") != "export-token-1" {
				t.Fatalf("export form = %v", r.Form)
			}
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			_, _ = w.Write([]byte(`{"data":"<p>` + officialCitation + `</p>"}`))
		case "/kcms2/article/abstract":
			detailCalls++
			writeHTML(w, `<html><head><meta name="citation_title" content="wrong"></head></html>`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	client := NewClient(ClientOptions{
		BaseURL:    srv.URL,
		HTTPClient: srv.Client(),
	})
	result, err := client.Search(context.Background(), model.Query{
		Q:     "知识图谱",
		Field: "topic",
		Sort:  "relevance",
		Size:  1,
	}, SearchOptions{EnrichCitations: true})
	if err != nil {
		t.Fatalf("Search returned error: %v", err)
	}

	if exportCalls != 1 {
		t.Fatalf("export calls = %d, want 1", exportCalls)
	}
	if detailCalls != 0 {
		t.Fatalf("detail calls = %d, want 0", detailCalls)
	}
	if got := result.Results[0].Citation; got != officialCitation {
		t.Fatalf("citation:\nwant: %s\n got: %s", officialCitation, got)
	}
}

func TestHTTPClientSearchWithCitationsRecordsExportAndDetailFailures(t *testing.T) {
	t.Parallel()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/", "/starter", "/kns8s/defaultresult/index":
			w.WriteHeader(http.StatusOK)
		case "/kns8s/brief/grid":
			writeHTML(w, searchGridHTML("", "1",
				rowHTMLWithExport(1, "题名", "/kcms2/article/abstract?v=one", "作者", "来源", "2026", "0", "0", "期刊", "CAPJ", "ABC", "export-token-1"),
			))
		case "/dm8/api/ShowExport", "/kcms2/article/abstract":
			writeHTML(w, `<html><title>安全验证</title><body>拖动下方拼图完成验证</body></html>`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	client := NewClient(ClientOptions{
		BaseURL:    srv.URL,
		HTTPClient: srv.Client(),
	})
	result, err := client.Search(context.Background(), model.Query{
		Q:     "知识图谱",
		Field: "topic",
		Sort:  "relevance",
		Size:  1,
	}, SearchOptions{EnrichCitations: true})
	if err != nil {
		t.Fatalf("Search returned error: %v", err)
	}

	if result.Results[0].CitationError == "" {
		t.Fatalf("expected citation error to be recorded")
	}
	if result.Results[0].Citation != "" {
		t.Fatalf("citation = %q, want empty", result.Results[0].Citation)
	}
}

func TestHTTPClientDetailUsesJournalPortalQuoteAPI(t *testing.T) {
	t.Parallel()

	const officialCitation = "[1]吴忠民.中国为什么如此重视现代化[J].东岳论丛,2025,46(08):5-14+191.DOI:10.15981/j.cnki.dongyueluncong.2025.08.020."
	var quoteCalls int
	var baseURL string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/portal/journal/portal/client/paper/abc":
			writeHTML(w, `<html><head>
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
<script>
function quoteDownChineseAndEnglish(contentId){
  $.ajax({url: '`+baseURL+`/portal/journal/portal//journal/api/getChineseEnglishQuotePaperFormat?paperId='+contentId});
}
</script>
<a onclick="quoteDown('abc')">引用</a>
</body></html>`)
		case "/portal/journal/portal//journal/api/getChineseEnglishQuotePaperFormat":
			quoteCalls++
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			_, _ = w.Write([]byte(`{"success":true,"data":{"gbt":"` + officialCitation + `"}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	baseURL = srv.URL

	client := NewClient(ClientOptions{
		BaseURL:    srv.URL,
		HTTPClient: srv.Client(),
	})
	detail, err := client.Detail(context.Background(), srv.URL+"/portal/journal/portal/client/paper/abc", false)
	if err != nil {
		t.Fatalf("Detail returned error: %v", err)
	}

	if quoteCalls != 1 {
		t.Fatalf("quote calls = %d, want 1", quoteCalls)
	}
	if detail.Citation != officialCitation {
		t.Fatalf("citation:\nwant: %s\n got: %s", officialCitation, detail.Citation)
	}
}

func TestHTTPClientDetectsSecurityVerificationPage(t *testing.T) {
	t.Parallel()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeHTML(w, `<html><title>安全验证</title><body>拖动下方拼图完成验证</body></html>`)
	}))
	defer srv.Close()

	client := NewClient(ClientOptions{
		BaseURL:    srv.URL,
		HTTPClient: srv.Client(),
	})
	req, err := client.newRequest(context.Background(), http.MethodGet, srv.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	_, err = client.doText(req)
	if !errors.Is(err, ErrCaptcha) {
		t.Fatalf("err = %v, want ErrCaptcha", err)
	}
}

func TestLooksLikeCaptchaDoesNotRejectNormalContentOrSuccessfulJSON(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		url  string
		body string
		want bool
	}{
		{name: "normal search with login dialog", url: "https://kns.cnki.net/search", body: `<input id="clientVerify-captchaType" value=""><div id="briefBox">验证码 安全验证 拖动下方拼图</div><!--验证码相关-->`, want: false},
		{name: "normal detail with login dialog", url: "https://kns.cnki.net/kcms2/article/abstract", body: `<div class="wx-tit"><h1>标题</h1></div><div>captcha 安全验证 拖动下方拼图</div>`, want: false},
		{name: "successful JSON", url: "https://kns.cnki.net/api", body: `{"code":1,"msg":"captcha is optional"}`, want: false},
		{name: "challenge page", url: "https://kns.cnki.net/verify/home", body: `<html><body>请完成安全验证</body></html>`, want: true},
		{name: "challenge phrase", url: "https://kns.cnki.net/path", body: `<html><body>拖动下方拼图完成验证</body></html>`, want: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			if got := looksLikeCaptcha(test.url, test.body); got != test.want {
				t.Fatalf("looksLikeCaptcha() = %v, want %v", got, test.want)
			}
		})
	}
}

func TestHTTPClientSearchExportsCitationsInBatchesAndRewritesSequences(t *testing.T) {
	t.Parallel()
	var batchSizes []int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/", "/kns8s/defaultresult/index":
			w.WriteHeader(http.StatusOK)
		case "/kns8s/brief/grid":
			rows := make([]string, 0, 21)
			for i := 1; i <= 21; i++ {
				rows = append(rows, rowHTMLWithExport(i, "题名"+strconv.Itoa(i), "/detail/"+strconv.Itoa(i), "作者", "来源", "2025", "0", "0", "期刊", "CJFQ", "FILE"+strconv.Itoa(i), "KEY"+strconv.Itoa(i)))
			}
			writeHTML(w, searchGridHTML("", "1", rows...))
		case "/dm8/API/GetExport":
			if r.Method != http.MethodPost {
				t.Fatalf("GetExport method = %s", r.Method)
			}
			if err := r.ParseForm(); err != nil {
				t.Fatal(err)
			}
			keys := strings.Split(r.Form.Get("filename"), ",")
			batchSizes = append(batchSizes, len(keys))
			if len(keys) > 20 || r.Form.Get("displaymode") != "GBTREFER" || r.Form.Get("uniplatform") != "NZKPT" || r.Form.Get("language") != "CHS" {
				t.Fatalf("GetExport form = %v", r.Form)
			}
			values := make([]string, 0, len(keys))
			for i := range keys {
				values = append(values, "[77] 作者"+strconv.Itoa(i+1)+". 论文[J].<br>")
			}
			payload, err := json.Marshal(map[string]any{"code": 1, "data": []map[string]any{{"mode": "GBTREFER", "value": values}}})
			if err != nil {
				t.Fatal(err)
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write(payload)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	client := NewClient(ClientOptions{BaseURL: srv.URL, HTTPClient: srv.Client()})
	result, err := client.Search(context.Background(), model.Query{Q: "批量", Field: "topic", Sort: "date", Size: 21}, SearchOptions{EnrichCitations: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(batchSizes) != 2 || batchSizes[0] != 20 || batchSizes[1] != 1 {
		t.Fatalf("batch sizes = %#v, want [20 1]", batchSizes)
	}
	if got := result.Results[0].Citation; got != "[1] 作者1. 论文[J]." {
		t.Fatalf("first citation = %q", got)
	}
	if got := result.Results[20].Citation; got != "[21] 作者1. 论文[J]." {
		t.Fatalf("last citation = %q", got)
	}
}

func TestHTTPClientCitationEnrichmentStopsAfterCaptcha(t *testing.T) {
	t.Parallel()
	var fallbackCalls int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/", "/kns8s/defaultresult/index":
			w.WriteHeader(http.StatusOK)
		case "/kns8s/brief/grid":
			writeHTML(w, searchGridHTML("", "1",
				rowHTMLWithExport(1, "第一篇", "/detail/1", "作者", "来源", "2025", "0", "0", "期刊", "CJFQ", "FILE1", "KEY1"),
				rowHTMLWithExport(2, "第二篇", "/detail/2", "作者", "来源", "2025", "0", "0", "期刊", "CJFQ", "FILE2", "KEY2"),
			))
		case "/dm8/API/GetExport":
			writeHTML(w, `<html><body>拖动下方拼图完成验证</body></html>`)
		case "/dm8/api/ShowExport", "/detail/1", "/detail/2":
			fallbackCalls++
			w.WriteHeader(http.StatusOK)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	client := NewClient(ClientOptions{BaseURL: srv.URL, HTTPClient: srv.Client()})
	result, err := client.Search(context.Background(), model.Query{Q: "熔断", Field: "topic", Sort: "relevance", Size: 2}, SearchOptions{EnrichCitations: true})
	if err != nil {
		t.Fatal(err)
	}
	if fallbackCalls != 0 {
		t.Fatalf("fallback requests after captcha = %d, want 0", fallbackCalls)
	}
	if result.Results[0].CitationError == "" || result.Results[1].CitationError == "" {
		t.Fatalf("captcha errors were not recorded: %#v", result.Results)
	}
}

func TestHTTPClientDetailUsesGetExportBeforeQuoteFallback(t *testing.T) {
	t.Parallel()
	var quoteCalls int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/detail":
			writeHTML(w, `<div class="wx-tit"><h1>论文</h1></div><input id="export-id" value="EXPORT-1"><input id="export-url" value="/dm8/API/GetExport">`)
		case "/dm8/API/GetExport":
			if r.Method != http.MethodPost {
				t.Fatalf("GetExport method = %s", r.Method)
			}
			if err := r.ParseForm(); err != nil {
				t.Fatal(err)
			}
			if r.Form.Get("filename") != "EXPORT-1" || r.Form.Get("displaymode") != "GBTREFER" {
				t.Fatalf("GetExport form = %v", r.Form)
			}
			_, _ = w.Write([]byte(`{"code":1,"data":[{"mode":"GBTREFER","value":["[9] 正式引文[J].<br>"]}]}`))
		case "/quote":
			quoteCalls++
			w.WriteHeader(http.StatusOK)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	client := NewClient(ClientOptions{BaseURL: srv.URL, HTTPClient: srv.Client()})
	detail, err := client.Detail(context.Background(), srv.URL+"/detail", false)
	if err != nil {
		t.Fatal(err)
	}
	if detail.Citation != "[1] 正式引文[J]." || quoteCalls != 0 {
		t.Fatalf("detail citation = %q, quote calls = %d", detail.Citation, quoteCalls)
	}
}

func TestHTTPClientDetailAndReferencesUseCitationRESTAPI(t *testing.T) {
	t.Parallel()
	var metricsCalls, referenceCalls int
	var starts []string
	var seenTypes []string
	var baseURL string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/detail":
			writeHTML(w, `<input id="paramkcmslink" value="v=ref-id&amp;uniplatform=NZKPT"><input id="apiHost" value="`+baseURL+`/restapi"><div id="quoted-references"><div id="nxgp-kcms-data-ref-references-journal" type="CJFDREF"></div><div id="nxgp-kcms-data-ref-references-journal-w" type="WWJDREF"></div></div><div class="wx-tit"><h1>论文</h1></div>`)
		case "/restapi/citation-api/v1/literature/quotations/metrics":
			metricsCalls++
			if r.URL.Query().Get("v") != "ref-id" || r.Header.Get("unitoken") != "" || r.Header.Get("uniplatform") != "NZKPT" || r.Header.Get("language") != "CHS" {
				t.Fatalf("metrics request query/header = %v / %v", r.URL.Query(), r.Header)
			}
			_, _ = w.Write([]byte(`{"code":0,"message":"success","data":[{"name":"references","value":"13"},{"name":"citations","value":"100"}]}`))
		case "/restapi/citation-api/v1/literature/references":
			referenceCalls++
			refType := r.URL.Query().Get("type")
			seenTypes = append(seenTypes, refType)
			if r.URL.Query().Get("size") != "10" {
				t.Fatalf("references query = %v", r.URL.Query())
			}
			starts = append(starts, r.URL.Query().Get("start"))
			start, _ := strconv.Atoi(r.URL.Query().Get("start"))
			var items []map[string]any
			total := 0
			switch refType {
			case "CJFDREF":
				total = 12
				count := 10
				if start == 11 {
					count = 2
				}
				for i := 0; i < count; i++ {
					index := start + i
					items = append(items, map[string]any{
						"authors": []map[string]string{{"title": "作者" + strconv.Itoa(index)}},
						"metadata": []map[string]string{
							{"name": "TI", "value": "参考文献" + strconv.Itoa(index)},
							{"name": "FLAG", "value": "[J]"},
							{"name": "LY", "value": "测试期刊"},
							{"name": "YE", "value": "2024"},
							{"name": "QI", "value": "02"},
						},
						"source": map[string]string{"title": "测试期刊", "year": "2024", "volume": "v.12;No.100", "issue": "02"},
					})
				}
			case "WWJDREF":
				total = 1
				items = append(items, map[string]any{
					"authors": []map[string]string{{"title": "Alice Smith"}, {"title": "Bob Lee"}},
					"metadata": []map[string]string{
						{"name": "TI", "value": "Deep Learning Survey"},
						{"name": "FLAG", "value": "[J]"},
						{"name": "LY", "value": "Nature"},
						{"name": "YE", "value": "2023"},
						{"name": "PD", "value": "2023-05-01"},
					},
					"source": map[string]any{"title": "Nature", "year": "2023", "volume": nil, "issue": nil},
				})
			}
			payload, err := json.Marshal(map[string]any{"code": 0, "data": map[string]any{"total": total, "data": items}})
			if err != nil {
				t.Fatal(err)
			}
			_, _ = w.Write(payload)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	baseURL = srv.URL
	client := NewClient(ClientOptions{BaseURL: srv.URL, HTTPClient: srv.Client()})

	detail, err := client.Detail(context.Background(), srv.URL+"/detail", true)
	if err != nil {
		t.Fatal(err)
	}
	if len(detail.References) != 13 || detail.References[0].Seq != 1 || detail.References[0].Text != "作者1. 参考文献1[J]. 测试期刊, 2024, 12(02)." {
		t.Fatalf("detail references = %#v", detail.References)
	}
	if detail.References[12].Text != "Alice Smith, Bob Lee. Deep Learning Survey[J]. Nature, 2023." {
		t.Fatalf("foreign reference = %q", detail.References[12].Text)
	}
	refs, err := client.References(context.Background(), srv.URL+"/detail")
	if err != nil {
		t.Fatal(err)
	}
	if len(refs) != 13 || metricsCalls != 2 || referenceCalls != 6 {
		t.Fatalf("refs=%d metrics=%d reference calls=%d types=%v", len(refs), metricsCalls, referenceCalls, seenTypes)
	}
	if strings.Join(starts, ",") != "1,11,1,1,11,1" {
		t.Fatalf("page starts = %v", starts)
	}
}

func TestHTTPClientReferencesKeepsFirstPageWhenPaginationReturns403(t *testing.T) {
	t.Parallel()
	var baseURL string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/detail":
			writeHTML(w, `<input id="paramkcmslink" value="v=ref-id&amp;uniplatform=NZKPT"><input id="apiHost" value="`+baseURL+`/restapi"><div id="quoted-references"><div type="CJFDREF"></div><div type="WWJDREF"></div></div><div class="wx-tit"><h1>论文</h1></div>`)
		case "/restapi/citation-api/v1/literature/quotations/metrics":
			_, _ = w.Write([]byte(`{"code":0,"data":[{"name":"references","value":"15"}]}`))
		case "/restapi/citation-api/v1/literature/references":
			if r.URL.Query().Get("start") == "11" {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			refType := r.URL.Query().Get("type")
			count := 10
			if refType == "WWJDREF" {
				count = 2
			}
			items := make([]map[string]any, 0, count)
			for i := 1; i <= count; i++ {
				items = append(items, map[string]any{
					"authors":  []map[string]string{{"title": refType + "-作者" + strconv.Itoa(i)}},
					"metadata": []map[string]string{{"name": "TI", "value": refType + "-题名" + strconv.Itoa(i)}, {"name": "FLAG", "value": "[J]"}},
				})
			}
			payload, _ := json.Marshal(map[string]any{"code": 0, "data": map[string]any{"total": 13, "data": items}})
			_, _ = w.Write(payload)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	baseURL = srv.URL

	client := NewClient(ClientOptions{BaseURL: srv.URL, HTTPClient: srv.Client()})
	refs, err := client.References(context.Background(), srv.URL+"/detail")
	if err != nil {
		t.Fatalf("unexpected error when pagination hits 403: %v", err)
	}
	if len(refs) != 12 {
		t.Fatalf("got %d refs, want 12 (10 CJFDREF + 2 WWJDREF)", len(refs))
	}
}

func TestHTTPClientDetailAndReferencesParseHTML(t *testing.T) {
	t.Parallel()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/kcms2/article/abstract" {
			http.NotFound(w, r)
			return
		}
		writeHTML(w, `<!doctype html>
<html><body>
<h1>基于深度学习的图像识别研究</h1>
<div class="author"><a>张三</a><a>李四</a></div>
<div class="orgn"><a>清华大学</a></div>
<div id="ChDivSummary">摘要内容。</div>
<p class="keywords"><a>深度学习；</a><a>图像识别</a></p>
<div class="top-tip">软件学报 2024年第3期 DOI：10.123/test 分类号：TP391</div>
<p class="funds">国家自然科学基金</p>
<span id="annotationcount">被引 12</span><span id="downloadcount">下载 34</span>
<div id="CataLogContent">
  <ul>
    <li>[1] 参考文献一.</li>
    <li>[2] 参考文献二.</li>
  </ul>
</div>
</body></html>`)
	}))
	defer srv.Close()

	client := NewClient(ClientOptions{
		BaseURL:    srv.URL,
		HTTPClient: srv.Client(),
	})
	detail, err := client.Detail(context.Background(), srv.URL+"/kcms2/article/abstract?v=abc", true)
	if err != nil {
		t.Fatalf("Detail returned error: %v", err)
	}
	if detail.Title != "基于深度学习的图像识别研究" || detail.Abstract != "摘要内容。" {
		t.Fatalf("detail parsed incorrectly: %#v", detail)
	}
	if strings.Join(detail.Authors, ",") != "张三,李四" {
		t.Fatalf("authors = %#v", detail.Authors)
	}
	if detail.DOI != "10.123/test" || detail.CLC != "TP391" || detail.Year != 2024 || detail.Cited != 12 || detail.Downloads != 34 {
		t.Fatalf("metadata parsed incorrectly: %#v", detail)
	}
	if len(detail.References) != 2 || detail.References[1].Text != "[2] 参考文献二." {
		t.Fatalf("references parsed incorrectly: %#v", detail.References)
	}

	refs, err := client.References(context.Background(), srv.URL+"/kcms2/article/abstract?v=abc")
	if err != nil {
		t.Fatalf("References returned error: %v", err)
	}
	if len(refs) != 2 || refs[0].Seq != 1 {
		t.Fatalf("refs parsed incorrectly: %#v", refs)
	}
}

func assertFormHas(t *testing.T, form url.Values, key string) {
	t.Helper()
	if form.Get(key) == "" {
		t.Fatalf("form key %q is empty; form=%v", key, form)
	}
}

func writeHTML(w http.ResponseWriter, body string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write([]byte(body))
}

func searchGridHTML(turnpage, maxPage string, rows ...string) string {
	var b strings.Builder
	b.WriteString(`<span>共找到<em>1,234</em>条</span>`)
	if turnpage != "" {
		b.WriteString(`<input id="hidTurnPage" value="` + turnpage + `">`)
	}
	if maxPage != "" {
		b.WriteString(`<span class="countPageMark" data-pagenum="` + maxPage + `"></span>`)
	}
	b.WriteString(`<table><tbody>`)
	for _, row := range rows {
		b.WriteString(row)
	}
	b.WriteString(`</tbody></table>`)
	return b.String()
}

func rowHTML(seq int, title, href, authors, source, date, cited, downloads, database string) string {
	return rowHTMLWithExport(seq, title, href, authors, source, date, cited, downloads, database, "", "", "")
}

func rowHTMLWithExport(seq int, title, href, authors, source, date, cited, downloads, database, dbName, fileName, exportKey string) string {
	var authorHTML strings.Builder
	for _, author := range strings.FieldsFunc(authors, func(r rune) bool {
		return r == ';' || r == '；' || r == ',' || r == '，'
	}) {
		author = strings.TrimSpace(author)
		if author == "" {
			continue
		}
		authorHTML.WriteString(`<a class="KnowledgeNetLink">` + author + `</a>`)
	}
	seqCell := strconv.Itoa(seq)
	if exportKey != "" {
		seqCell = `<input class="cbItem" value="` + exportKey + `">` + seqCell + `</input>`
	}
	return `<tr>` +
		`<td class="seq">` + seqCell + `</td>` +
		`<td class="name"><a class="fz14" href="` + href + `">` + title + `</a></td>` +
		`<td class="author">` + authorHTML.String() + `</td>` +
		`<td class="source"><a>` + source + `</a></td>` +
		`<td class="date">` + date + `</td>` +
		`<td class="quote">` + cited + `</td>` +
		`<td class="download">` + downloads + `</td>` +
		`<td class="data">` + database + `</td>` +
		exportCellHTML(dbName, fileName) +
		`</tr>`
}

func exportCellHTML(dbName, fileName string) string {
	if dbName == "" || fileName == "" {
		return ""
	}
	return `<td class="operat"><a class="icon-collect" data-dbname="` + dbName + `" data-resource="JOURNAL" data-filename="` + fileName + `"><i></i></a><a class="icon-quote" title="引用" href="javascript:void(0)"><i></i></a></td>`
}
