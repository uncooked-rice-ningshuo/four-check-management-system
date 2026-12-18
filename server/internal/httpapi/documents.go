package httpapi

import (
	"errors"
	"four-check-management-system/server/internal/documentpreview"
	"four-check-management-system/server/internal/storage"
	"four-check-management-system/server/internal/studentauth"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"strconv"
)

func registerDocuments(group *gin.RouterGroup, s *documentpreview.Service, auth func(*gin.Context) (studentauth.Principal, bool)) {
	register := func(path string, reports bool) {
		handle := func(c *gin.Context) {
			c.Header("Cache-Control", "private, no-store")
			student, account := "", ""
			if auth != nil {
				p, ok := auth(c)
				if !ok {
					return
				}
				if p.MustChangePassword || p.StudentID == "" {
					writeError(c, 403, "PASSWORD_CHANGE_REQUIRED", "请先修改密码")
					return
				}
				student, account = p.StudentID, p.ID
			}
			ctx := c.Request.Context()
			id := c.Param("id")
			invalid := func() { writeError(c, 400, "INVALID_REQUEST", "参数无效") }
			if id == "" {
				page, e := strconv.Atoi(c.DefaultQuery("page", "1"))
				size, f := strconv.Atoi(c.DefaultQuery("pageSize", "20"))
				if e != nil || f != nil || page < 1 || page > 1000000 || size < 1 || size > 100 {
					invalid()
					return
				}
				items, total, err := s.List(ctx, reports, student, page, size)
				if err != nil {
					writeError(c, 500, "DOCUMENT_LIST_FAILED", "列表读取失败")
					return
				}
				c.JSON(200, gin.H{"items": items, "total": total, "page": page, "pageSize": size})
				return
			}
			if uuid.Validate(id) != nil {
				invalid()
				return
			}
			n := 0
			if raw := c.Param("page"); raw != "" {
				var e error
				n, e = strconv.Atoi(raw)
				if e != nil || n < 1 || c.Query("version") == "" {
					invalid()
					return
				}
			}
			manifest, data, err := s.Read(ctx, reports, student, id, c.Query("version"), n)
			switch {
			case errors.Is(err, storage.ErrObjectMissing):
				writeError(c, 404, "DOCUMENT_NOT_FOUND", "文书不存在或已更新")
			case errors.Is(err, documentpreview.ErrChanged):
				writeError(c, 409, "DOCUMENT_CHANGED", "文书已更新，请刷新")
			case err != nil:
				writeError(c, 503, "PREVIEW_FAILED", "文书暂时无法预览，请稍后重试")
			default:
				if err = s.Audit(ctx, account, id, manifest.Version, n); err != nil {
					writeError(c, 503, "PREVIEW_FAILED", "文书暂时无法预览，请稍后重试")
					return
				}
				if n == 0 {
					c.JSON(200, manifest)
				} else {
					c.Data(200, "image/png", data)
				}
			}
		}
		group.GET(path, handle)
		group.GET(path+"/:id/preview", handle)
		group.GET(path+"/:id/preview/:page", handle)
	}
	if auth == nil {
		register("/reports", true)
	}
	register("/disciplines", false)
}
