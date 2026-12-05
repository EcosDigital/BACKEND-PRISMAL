package herramientas

import (
	"strings"

	"gorm.io/gorm"
)

// ProductoCatalogo es un producto del catálogo de la sede, tal como lo ve un
// agente que atiende clientes: sin cantidades, solo si está disponible.
type ProductoCatalogo struct {
	Codigo        string   `json:"codigo"`
	Nombre        string   `json:"nombre"`
	Descripcion   string   `json:"descripcion"`
	PrecioPublico *float64 `json:"precio_publico"`
	Disponible    bool     `json:"disponible"`
	TieneFoto     bool     `json:"tiene_foto"`
}

// FotoProducto es la foto de un producto del catálogo.
type FotoProducto struct {
	Codigo        string
	Nombre        string
	ImagenURL     string   `gorm:"column:imagen_url"`
	PrecioPublico *float64 `gorm:"column:precio_publico"`
}

// FotosDeProductos devuelve, de los códigos dados, los productos del catálogo
// de la sede que tienen foto (máximo 5).
func FotosDeProductos(db *gorm.DB, sedeID int64, codigos []string) ([]FotoProducto, error) {

	if len(codigos) == 0 {
		return []FotoProducto{}, nil
	}

	var results []FotoProducto
	err := db.Raw(`
		SELECT DISTINCT a.codigo, a.nombre, a.imagen_url, ca.precio_publico
		FROM inventario.cfg_catalogos c
		JOIN inventario.cfg_catalogo_articulos ca ON ca.id_catalogo = c.id
		JOIN inventario.cfg_articulos a ON a.id = ca.id_articulo AND a.is_active
		WHERE c.id_sede = ? AND c.is_active AND a.imagen_url IS NOT NULL AND a.codigo IN ?
		LIMIT 5`, sedeID, codigos).Scan(&results).Error

	if results == nil {
		results = []FotoProducto{}
	}
	return results, err
}

// BuscarProductos busca en el catálogo de la sede los productos cuyo nombre o
// descripción tenga alguna de las palabras; primero los que tienen más.
func BuscarProductos(db *gorm.DB, sedeID int64, palabras []string) ([]ProductoCatalogo, error) {

	var condiciones []string
	var args []interface{}
	for _, p := range palabras {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		condiciones = append(condiciones, "(CASE WHEN a.nombre ILIKE ? OR COALESCE(a.descripcion, '') ILIKE ? THEN 1 ELSE 0 END)")
		args = append(args, "%"+p+"%", "%"+p+"%")
	}

	if len(condiciones) == 0 {
		return []ProductoCatalogo{}, nil
	}

	consulta := `
		SELECT codigo, nombre, descripcion, precio_publico, disponible, tiene_foto FROM (
			SELECT a.codigo, a.nombre, COALESCE(a.descripcion, '') AS descripcion, ca.precio_publico,
			       COALESCE(SUM(e.stock_actual), 0) > 0 AS disponible,
			       a.imagen_url IS NOT NULL AS tiene_foto,
			       ` + strings.Join(condiciones, " + ") + ` AS puntaje
			FROM inventario.cfg_catalogos c
			JOIN inventario.cfg_catalogo_articulos ca ON ca.id_catalogo = c.id
			JOIN inventario.cfg_articulos a ON a.id = ca.id_articulo AND a.is_active
			LEFT JOIN inventario.inv_existencias_articulos e ON e.id_articulo = a.id
			     AND e.id_bodega IN (SELECT id FROM inventario.cfg_bodegas WHERE id_sede = ? AND is_active)
			WHERE c.id_sede = ? AND c.is_active
			GROUP BY a.id, a.codigo, a.nombre, a.descripcion, ca.precio_publico, a.imagen_url
		) t
		WHERE puntaje > 0
		ORDER BY puntaje DESC, disponible DESC, nombre
		LIMIT 10`

	args = append(args, sedeID, sedeID)

	var results []ProductoCatalogo
	err := db.Raw(consulta, args...).Scan(&results).Error

	if results == nil {
		results = []ProductoCatalogo{}
	}
	return results, err
}
