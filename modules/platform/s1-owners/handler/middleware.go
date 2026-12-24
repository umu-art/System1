package handler

import "github.com/labstack/echo/v4"

// OnlyFor применяет mw только к маршруту path, остальные маршруты группы пропускает без него.
func OnlyFor(path string, mw echo.MiddlewareFunc) echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		protected := mw(next)
		return func(c echo.Context) error {
			if c.Path() == path {
				return protected(c)
			}
			return next(c)
		}
	}
}
