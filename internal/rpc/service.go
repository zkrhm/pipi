// Package rpc exposes the pipi write API over Connect (and so over gRPC and
// gRPC-Web), plus an MCP façade in mcp.go. Both call internal/api in-process:
// the rules live there once, and neither transport loops back over the network.
package rpc

import (
	"context"
	"errors"

	"connectrpc.com/connect"

	"github.com/zkrhm/pipi/internal/api"
	"github.com/zkrhm/pipi/internal/diag"
	pipiv1 "github.com/zkrhm/pipi/internal/gen/pipi/v1"
	"github.com/zkrhm/pipi/internal/guide"
	"github.com/zkrhm/pipi/internal/ws"
)

// Service adapts api.API to the generated Connect handler interface.
type Service struct {
	a *api.API
}

func NewService(a *api.API) *Service { return &Service{a: a} }

// wrap maps an api error kind to a Connect code, so a caller can branch on the
// code instead of parsing the message.
func wrap(err error) *connect.Error {
	switch {
	case errors.Is(err, api.ErrNotFound):
		return connect.NewError(connect.CodeNotFound, err)
	case errors.Is(err, api.ErrConflict):
		return connect.NewError(connect.CodeFailedPrecondition, err)
	case errors.Is(err, api.ErrExists):
		return connect.NewError(connect.CodeAlreadyExists, err)
	case errors.Is(err, api.ErrInvalid), errors.Is(err, api.ErrAmbiguous):
		return connect.NewError(connect.CodeInvalidArgument, err)
	default:
		return connect.NewError(connect.CodeInternal, err)
	}
}

func (s *Service) Check(_ context.Context, req *connect.Request[pipiv1.CheckRequest]) (*connect.Response[pipiv1.CheckResponse], error) {
	diags, summary, err := s.a.Check(req.Msg.GetSite())
	if err != nil {
		return nil, wrap(err)
	}
	return connect.NewResponse(&pipiv1.CheckResponse{
		Diagnostics: pbDiags(diags),
		Errors:      int32(diags.Errors()),
		Warnings:    int32(len(diags) - diags.Errors()),
		Summary:     summary,
	}), nil
}

func (s *Service) GetWorkspace(_ context.Context, _ *connect.Request[pipiv1.GetWorkspaceRequest]) (*connect.Response[pipiv1.GetWorkspaceResponse], error) {
	info, err := s.a.Workspace()
	if err != nil {
		return nil, wrap(err)
	}
	out := &pipiv1.GetWorkspaceResponse{
		Root: info.Root, Name: info.Name,
		Pages: int32(info.Pages), Cards: int32(info.Cards), Open: int32(info.Open),
	}
	for _, si := range info.Sites {
		s := &pipiv1.SiteInfo{
			Alias: si.Alias, Title: si.Title, ThemeName: si.Theme,
			Lang: si.Lang, Dir: si.Dir, Theme: pbTheme(si.Vocabulary),
		}
		for _, p := range si.Pages {
			s.Pages = append(s.Pages, pbPage(p))
		}
		out.Sites = append(out.Sites, s)
	}
	return connect.NewResponse(out), nil
}

func (s *Service) ListCards(_ context.Context, req *connect.Request[pipiv1.ListCardsRequest]) (*connect.Response[pipiv1.ListCardsResponse], error) {
	m := req.Msg
	cards, total, err := s.a.ListCards(api.Filter{
		Site: m.GetSite(), Page: m.GetPage(), Kind: m.GetKind(), IDPrefix: m.GetIdPrefix(),
		Type: m.GetType(), Status: m.GetStatus(), System: m.GetSystem(), Owner: m.GetOwner(),
		OwnerKind: m.GetOwnerKind(), OpenOnly: m.GetOpenOnly(), Limit: int(m.GetLimit()),
	})
	if err != nil {
		return nil, wrap(err)
	}
	out := &pipiv1.ListCardsResponse{Total: int32(total)}
	for _, c := range cards {
		out.Cards = append(out.Cards, pbMeta(c))
	}
	return connect.NewResponse(out), nil
}

func (s *Service) GetCard(_ context.Context, req *connect.Request[pipiv1.GetCardRequest]) (*connect.Response[pipiv1.GetCardResponse], error) {
	c, err := s.a.GetCard(req.Msg.GetId(), req.Msg.GetSite())
	if err != nil {
		return nil, wrap(err)
	}
	return connect.NewResponse(&pipiv1.GetCardResponse{
		Meta: pbMeta(c.Meta), Content: c.Content, Revision: c.Revision,
	}), nil
}

func (s *Service) WriteCard(_ context.Context, req *connect.Request[pipiv1.WriteCardRequest]) (*connect.Response[pipiv1.WriteResult], error) {
	m := req.Msg
	r, err := s.a.WriteCard(m.GetId(), m.GetSite(), m.GetContent(), m.GetRevision(), m.GetForce())
	if err != nil {
		return nil, wrap(err)
	}
	return connect.NewResponse(pbResult(r)), nil
}

func (s *Service) PatchCard(_ context.Context, req *connect.Request[pipiv1.PatchCardRequest]) (*connect.Response[pipiv1.WriteResult], error) {
	m := req.Msg
	r, err := s.a.PatchCard(m.GetId(), m.GetSite(), patchFrom(m.GetSet(), m.GetBody()), m.GetRevision(), m.GetForce())
	if err != nil {
		return nil, wrap(err)
	}
	return connect.NewResponse(pbResult(r)), nil
}

// patchFrom converts the proto patch to api.Patch. Proto presence is what
// separates "leave alone" from "clear".
func patchFrom(p *pipiv1.CardPatch, b *pipiv1.BodyEdit) api.Patch {
	var out api.Patch
	if p != nil {
		out.Kind = p.Kind
		out.Type = p.Type
		out.Status = p.Status
		out.System = p.System
		out.Section = p.Section
		out.Parent = p.Parent
		out.Title = p.Title
		if l := p.GetOwners(); l != nil {
			v := l.GetValues()
			out.Owners = &v
		}
		if l := p.GetRelates(); l != nil {
			v := l.GetValues()
			out.Relates = &v
		}
		if l := p.GetDependsOn(); l != nil {
			v := l.GetValues()
			out.DependsOn = &v
		}
	}
	if b != nil {
		switch op := b.GetOp().(type) {
		case *pipiv1.BodyEdit_Replace:
			v := op.Replace
			out.BodyReplace = &v
		case *pipiv1.BodyEdit_Append:
			v := op.Append
			out.BodyAppend = &v
		}
	}
	return out
}

func (s *Service) CreateCard(_ context.Context, req *connect.Request[pipiv1.CreateCardRequest]) (*connect.Response[pipiv1.WriteResult], error) {
	m := req.Msg
	r, err := s.a.CreateCard(m.GetSite(), m.GetPage(), m.GetId(), m.GetContent(), m.GetRevision(), m.GetOverwrite(), m.GetForce())
	if err != nil {
		return nil, wrap(err)
	}
	return connect.NewResponse(pbResult(r)), nil
}

func (s *Service) DeleteCard(_ context.Context, req *connect.Request[pipiv1.DeleteCardRequest]) (*connect.Response[pipiv1.WriteResult], error) {
	m := req.Msg
	r, err := s.a.DeleteCard(m.GetId(), m.GetSite(), m.GetRevision(), m.GetForce())
	if err != nil {
		return nil, wrap(err)
	}
	return connect.NewResponse(pbResult(r)), nil
}

func (s *Service) GetPage(_ context.Context, req *connect.Request[pipiv1.GetPageRequest]) (*connect.Response[pipiv1.GetPageResponse], error) {
	p, err := s.a.GetPage(req.Msg.GetSite(), req.Msg.GetPage())
	if err != nil {
		return nil, wrap(err)
	}
	return connect.NewResponse(&pipiv1.GetPageResponse{
		Info: pbPage(p.Info), Content: p.Content, Revision: p.Revision,
	}), nil
}

func (s *Service) WritePage(_ context.Context, req *connect.Request[pipiv1.WritePageRequest]) (*connect.Response[pipiv1.WriteResult], error) {
	m := req.Msg
	r, err := s.a.WritePage(m.GetSite(), m.GetPage(), m.GetContent(), m.GetRevision(), m.GetForce())
	if err != nil {
		return nil, wrap(err)
	}
	return connect.NewResponse(pbResult(r)), nil
}

func (s *Service) GetGuide(_ context.Context, _ *connect.Request[pipiv1.GetGuideRequest]) (*connect.Response[pipiv1.GetGuideResponse], error) {
	return connect.NewResponse(&pipiv1.GetGuideResponse{Markdown: guide.Cards}), nil
}

// ---------- conversions ----------

func pbDiags(l diag.List) []*pipiv1.Diagnostic {
	out := make([]*pipiv1.Diagnostic, 0, len(l))
	for _, d := range l {
		out = append(out, &pipiv1.Diagnostic{
			Code: d.Code, Level: string(d.Level), File: d.File, Line: int32(d.Line),
			Card: d.Card, Field: d.Field, Value: d.Value, Allowed: d.Allowed,
			Message: d.Message, Hint: d.Hint, Text: d.String(),
		})
	}
	return out
}

func pbResult(r *api.Result) *pipiv1.WriteResult {
	return &pipiv1.WriteResult{
		Ok: r.OK, File: r.File, Revision: r.Revision, Reverted: r.Reverted,
		Introduced:  pbDiags(r.Introduced),
		Diagnostics: pbDiags(r.Diagnostics),
	}
}

func pbMeta(c api.CardMeta) *pipiv1.CardMeta {
	return &pipiv1.CardMeta{
		Id: c.ID, Site: c.Site, Page: c.Page, File: c.File,
		Kind: c.Kind, Type: c.Type, Status: c.Status, System: c.System,
		Owners: c.Owners, MachineOwners: c.MachineOwners, Section: c.Section, Title: c.Title, Parent: c.Parent,
		Relates: c.Relates, DependsOn: c.DependsOn, Open: c.Open, Revision: c.Revision,
	}
}

func pbPage(p api.PageInfo) *pipiv1.PageInfo {
	return &pipiv1.PageInfo{
		Name: p.Name, Title: p.Title, File: p.File,
		Cards: int32(p.Cards), Open: int32(p.Open), Sections: p.Sections,
	}
}

func pbTheme(t *ws.Theme) *pipiv1.Theme {
	if t == nil {
		return nil
	}
	out := &pipiv1.Theme{Name: t.Name, Owners: t.Owners, Closed: t.Closed, Machines: t.Machines}
	for _, s := range t.Statuses {
		out.Statuses = append(out.Statuses, &pipiv1.Entry{Key: s.Key, Label: s.Label})
	}
	for _, e := range t.Systems {
		out.Systems = append(out.Systems, &pipiv1.Entry{Key: e.Key, Label: e.Label})
	}
	for _, e := range t.Types {
		out.Types = append(out.Types, &pipiv1.Entry{Key: e.Key, Label: e.Label})
	}
	for _, e := range t.Fields {
		out.Fields = append(out.Fields, &pipiv1.Entry{Key: e.Key, Label: e.Label})
	}
	return out
}
