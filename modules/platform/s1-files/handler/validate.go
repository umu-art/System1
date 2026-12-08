package handler

import (
	"fmt"
	"math"
	"mime"
	"net/url"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/labstack/echo/v4"

	filesapi "s1_files_api/models"
	"system1/platform/internal/apperr"
	"system1/platform/internal/httpx"
)

const (
	// maxText — длина столбцов name и mime_type в базе.
	maxText         = 255
	defaultPage     = 0
	defaultPageSize = 20
	maxPageSize     = 100
)

// pageParams читает необязательные page и size.
func pageParams(c echo.Context) (int32, int32, error) {
	page, err := httpx.QueryInt(c, "page", defaultPage, 0, math.MaxInt32)
	if err != nil {
		return 0, 0, err
	}
	size, err := httpx.QueryInt(c, "size", defaultPageSize, 1, maxPageSize)
	if err != nil {
		return 0, 0, err
	}
	return page, size, nil
}

// parseUUID читает обязательное поле тела запроса в формате UUID.
func parseUUID(name, value string) (uuid.UUID, error) {
	if value == "" {
		return uuid.Nil, apperr.Invalid(name + " is required")
	}
	id, err := uuid.Parse(value)
	if err != nil {
		return uuid.Nil, apperr.Invalid(name + " must be a uuid")
	}
	return id, nil
}

// checkImport проверяет поля запроса на импорт файла по ссылке.
func checkImport(src filesapi.FileSource, kind filesapi.FileKind, mimeType, name string) error {
	if err := checkSource(src); err != nil {
		return err
	}
	if err := checkKind(kind); err != nil {
		return err
	}
	return checkMeta(mimeType, name)
}

func checkKind(kind filesapi.FileKind) error {
	switch kind {
	case filesapi.FILEKIND_PHOTO, filesapi.FILEKIND_VIDEO, filesapi.FILEKIND_AUDIO, filesapi.FILEKIND_DOCUMENT:
		return nil
	case "":
		return apperr.Invalid("kind is required")
	default:
		return apperr.Invalid("kind must be one of photo, video, audio, document")
	}
}

// checkSource проверяет, что ссылка — абсолютный адрес http или https.
func checkSource(src filesapi.FileSource) error {
	if src.Url == "" {
		return apperr.Invalid("source.url is required")
	}
	u, err := url.Parse(src.Url)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return apperr.Invalid("source.url must be an http or https url")
	}
	return nil
}

// checkMeta проверяет необязательные mimeType и name, пустые значения пропускаются.
func checkMeta(mimeType, name string) error {
	if mimeType != "" {
		t, _, err := mime.ParseMediaType(mimeType)
		if typ, sub, ok := strings.Cut(t, "/"); err != nil || !ok || typ == "" || sub == "" {
			return apperr.Invalid("mimeType must be a MIME type")
		}
	}
	for _, f := range []struct{ name, value string }{{"mimeType", mimeType}, {"name", name}} {
		if utf8.RuneCountInString(f.value) > maxText {
			return apperr.Invalid(fmt.Sprintf("%s must be at most %d characters", f.name, maxText))
		}
	}
	return nil
}
