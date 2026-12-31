// SPDX-License-Identifier: Apache-2.0

package document

import (
	"bytes"
	"context"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/ostendorf-cloud/cv/internal/api/gen"
	"github.com/ostendorf-cloud/cv/internal/cv"
	"github.com/ostendorf-cloud/cv/internal/metrics"
	"github.com/ostendorf-cloud/cv/internal/problem"
)

// DefaultLanguage is the language of a request without lang.
const DefaultLanguage = "de"

// Handlers implements the strict server interface of the contract.
type Handlers struct {
	store   *Store
	metrics *metrics.Metrics
}

var _ gen.StrictServerInterface = (*Handlers)(nil)

// NewHandlers builds the handlers over the documents in store. metrics may be nil.
func NewHandlers(store *Store, m *metrics.Metrics) *Handlers {
	return &Handlers{store: store, metrics: m}
}

// bytesResponse is the answer 200: the bytes the store rendered, not an encoded value.
type bytesResponse struct {
	doc Document
}

func (r bytesResponse) VisitGetProjectsResponse(w http.ResponseWriter) error {
	return r.VisitGetCvResponse(w)
}
func (f headResponse) VisitHeadProjectsResponse(w http.ResponseWriter) error { return f(w) }

// GetProjects serves the projects from the same publication as the full CV.
func (h *Handlers) GetProjects(_ context.Context, r gen.GetProjectsRequestObject) (gen.GetProjectsResponseObject, error) {
	lang := DefaultLanguage
	if r.Params.Lang != nil {
		lang = string(*r.Params.Lang)
	}
	d, ok := (*h.store.docs.Load())["projects/"+lang]
	if !ok {
		return nil, problem.ErrInvalidLanguage
	}
	if r.Params.IfNoneMatch != nil && matches(*r.Params.IfNoneMatch, d.ETag) {
		return gen.GetProjects304Response{Headers: gen.GetProjects304ResponseHeaders{ETag: d.ETag}}, nil
	}
	return bytesResponse{doc: d}, nil
}

// HeadProjects reuses the GET validator and entity tag.
func (h *Handlers) HeadProjects(ctx context.Context, r gen.HeadProjectsRequestObject) (gen.HeadProjectsResponseObject, error) {
	v, err := h.GetProjects(ctx, gen.GetProjectsRequestObject{Params: gen.GetProjectsParams{Lang: (*gen.GetProjectsParamsLang)(r.Params.Lang), IfNoneMatch: r.Params.IfNoneMatch}})
	if err != nil {
		return nil, err
	}
	return headResponse(v.VisitGetProjectsResponse), nil
}

func (r bytesResponse) VisitGetCvResponse(w http.ResponseWriter) error {
	h := w.Header()
	h.Set("Content-Type", "application/json")
	h.Set("Content-Length", strconv.Itoa(len(r.doc.Body)))
	h.Set("ETag", r.doc.ETag)
	w.WriteHeader(http.StatusOK)
	_, err := w.Write(r.doc.Body)
	return err
}

// GetCv serves the document of one language, or 304 when the client holds it.
func (h *Handlers) GetCv(_ context.Context, request gen.GetCvRequestObject) (gen.GetCvResponseObject, error) {
	lang := DefaultLanguage
	if request.Params.Lang != nil {
		lang = string(*request.Params.Lang)
	}
	doc, ok := h.store.Get(lang)
	if !ok {
		return nil, problem.ErrInvalidLanguage
	}
	if request.Params.IfNoneMatch != nil && matches(*request.Params.IfNoneMatch, doc.ETag) {
		h.observe(lang, metrics.ResultNotModified)
		return gen.GetCv304Response{Headers: gen.GetCv304ResponseHeaders{ETag: doc.ETag}}, nil
	}
	h.observe(lang, metrics.ResultOK)
	return bytesResponse{doc: doc}, nil
}

const pdfCacheControl = "private, no-cache"

// GetCvPdf serves the PDF of one language, 304 when the client holds it, or 503 when the
// service holds no PDF of the language.
func (h *Handlers) GetCvPdf(_ context.Context, request gen.GetCvPdfRequestObject) (gen.GetCvPdfResponseObject, error) {
	lang := DefaultLanguage
	if request.Params.Lang != nil {
		lang = string(*request.Params.Lang)
	}
	if !slices.Contains(cv.Languages, lang) {
		return nil, problem.ErrInvalidLanguage
	}
	doc, ok := h.store.pdf(lang, request.Params.Contact, request.Params.SkillLevels)
	if !ok {
		h.observePDF(lang, metrics.ResultUnavailable)
		return nil, problem.ErrPDFUnavailable
	}
	if request.Params.IfNoneMatch != nil && matches(*request.Params.IfNoneMatch, doc.ETag) {
		h.observePDF(lang, metrics.ResultNotModified)
		return gen.GetCvPdf304Response{Headers: gen.GetCvPdf304ResponseHeaders{ETag: doc.ETag}}, nil
	}
	h.observePDF(lang, metrics.ResultOK)
	return gen.GetCvPdf200ApplicationpdfResponse{
		Body:          bytes.NewReader(doc.Body),
		ContentLength: int64(len(doc.Body)),
		Headers: gen.GetCvPdf200ResponseHeaders{
			ETag:               doc.ETag,
			CacheControl:       pdfCacheControl,
			ContentDisposition: `inline; filename="` + cv.PDFFileName(lang) + `"`,
		},
	}, nil
}

func (h *Handlers) observePDF(lang, result string) {
	if h.metrics != nil {
		h.metrics.ObservePDF(lang, result)
	}
}

func (h *Handlers) observe(lang, result string) {
	if h.metrics != nil {
		h.metrics.ObserveDocument(lang, result)
	}
}

// matches implements If-None-Match: a list of entity tags or *, compared weakly.
func matches(header, etag string) bool {
	for part := range strings.SplitSeq(header, ",") {
		part = strings.TrimSpace(part)
		if part == "*" || strings.TrimPrefix(part, "W/") == etag {
			return true
		}
	}
	return false
}

// headResponse reuses the GET visitor so conditional responses have identical headers.
type headResponse func(http.ResponseWriter) error

func (f headResponse) VisitHeadCvResponse(w http.ResponseWriter) error    { return f(w) }
func (f headResponse) VisitHeadCvPdfResponse(w http.ResponseWriter) error { return f(w) }

// HeadCv selects the JSON representation without sending its bytes.
func (h *Handlers) HeadCv(ctx context.Context, r gen.HeadCvRequestObject) (gen.HeadCvResponseObject, error) {
	v, err := h.GetCv(ctx, gen.GetCvRequestObject{Params: gen.GetCvParams{Lang: (*gen.GetCvParamsLang)(r.Params.Lang), IfNoneMatch: r.Params.IfNoneMatch}})
	if err != nil {
		return nil, err
	}
	return headResponse(v.VisitGetCvResponse), nil
}

// HeadCvPdf selects the PDF variant without sending its bytes.
func (h *Handlers) HeadCvPdf(ctx context.Context, r gen.HeadCvPdfRequestObject) (gen.HeadCvPdfResponseObject, error) {
	v, err := h.GetCvPdf(ctx, gen.GetCvPdfRequestObject{Params: gen.GetCvPdfParams{Lang: (*gen.GetCvPdfParamsLang)(r.Params.Lang), Contact: r.Params.Contact, SkillLevels: r.Params.SkillLevels, IfNoneMatch: r.Params.IfNoneMatch}})
	if err != nil {
		return nil, err
	}
	return headResponse(v.VisitGetCvPdfResponse), nil
}

type logoResponse struct {
	body   []byte
	etag   string
	cached bool
}

func (r logoResponse) VisitGetTechnologyLogoResponse(w http.ResponseWriter) error {
	return r.write(w, true)
}

func (r logoResponse) VisitHeadTechnologyLogoResponse(w http.ResponseWriter) error {
	return r.write(w, false)
}

func (r logoResponse) write(w http.ResponseWriter, send bool) error {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("ETag", r.etag)
	if r.cached {
		w.WriteHeader(http.StatusNotModified)
		return nil
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Content-Length", strconv.Itoa(len(r.body)))
	w.WriteHeader(http.StatusOK)
	if send {
		_, err := w.Write(r.body)
		return err
	}
	return nil
}

func (h *Handlers) logo(digest string, condition *string) (logoResponse, error) {
	body, ok := h.store.logos[digest]
	if !ok {
		return logoResponse{}, problem.ErrNotFound
	}
	etag := strconv.Quote(digest)
	return logoResponse{body: body, etag: etag, cached: condition != nil && matches(*condition, etag)}, nil
}

// GetTechnologyLogo serves only PNGs verified at startup.
func (h *Handlers) GetTechnologyLogo(_ context.Context, r gen.GetTechnologyLogoRequestObject) (gen.GetTechnologyLogoResponseObject, error) {
	return h.logo(r.Sha256, r.Params.IfNoneMatch)
}

// HeadTechnologyLogo checks the same validator without writing the image.
func (h *Handlers) HeadTechnologyLogo(_ context.Context, r gen.HeadTechnologyLogoRequestObject) (gen.HeadTechnologyLogoResponseObject, error) {
	return h.logo(r.Sha256, r.Params.IfNoneMatch)
}
