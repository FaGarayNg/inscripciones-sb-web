package handlers

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"servidor-angular/models"
	"servidor-angular/repository"

	"github.com/gorilla/mux"
	"github.com/xuri/excelize/v2"
	"go.mongodb.org/mongo-driver/bson/primitive"
	"go.mongodb.org/mongo-driver/mongo"
)

// AbanderadoHandler handles HTTP requests for the abanderados list.
type AbanderadoHandler struct {
	repo *repository.AbanderadoRepository
}

// NewAbanderadoHandler creates a new abanderado handler.
func NewAbanderadoHandler() *AbanderadoHandler {
	return &AbanderadoHandler{
		repo: repository.NewAbanderadoRepository(),
	}
}

// GetAllAbanderados handles GET /api/abanderados.
func (h *AbanderadoHandler) GetAllAbanderados(w http.ResponseWriter, r *http.Request) {
	abanderados, err := h.repo.FindAll()
	if err != nil {
		http.Error(w, "Error al obtener abanderados", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(abanderados)
}

// ImportAbanderados handles POST /api/admin/abanderados/import.
//
// La plantilla de referencia trae 4 columnas, leídas por posición:
// A = N° (orden de subida), B = Apellido y nombre, C = DNI, D = Curso.
// El N° indica el orden en que se cargaron; si ya está ocupado se reasigna al
// siguiente libre, así que nunca quedan dos aspirantes con el mismo número.
// Se aceptan también planillas viejas de 3 columnas (A = Nombre, B = DNI,
// C = Curso), que numeran en orden de fila. El DNI se usa para no duplicar
// abanderados ya cargados.
func (h *AbanderadoHandler) ImportAbanderados(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseMultipartForm(10 << 20); err != nil { // 10 MB max
		http.Error(w, "Error al leer el archivo", http.StatusBadRequest)
		return
	}

	file, header, err := r.FormFile("file")
	if err != nil {
		http.Error(w, "Error al obtener el archivo", http.StatusBadRequest)
		return
	}
	defer file.Close()

	if !strings.HasSuffix(strings.ToLower(header.Filename), ".xlsx") {
		http.Error(w, "Solo se permiten archivos .xlsx", http.StatusBadRequest)
		return
	}

	f, err := excelize.OpenReader(file)
	if err != nil {
		http.Error(w, "Error al abrir el archivo Excel", http.StatusBadRequest)
		return
	}
	defer f.Close()

	// Preferimos la hoja "Hoja1" y, si no existe, usamos la primera.
	sheets := f.GetSheetList()
	if len(sheets) == 0 {
		http.Error(w, "El archivo no tiene ninguna hoja", http.StatusBadRequest)
		return
	}

	sheet := "Hoja1"
	if !containsSheet(sheets, sheet) {
		sheet = sheets[0]
	}

	rows, err := f.GetRows(sheet)
	if err != nil {
		http.Error(w, "Error al leer las filas del Excel", http.StatusBadRequest)
		return
	}
	if len(rows) < 1 {
		http.Error(w, "El archivo no tiene filas", http.StatusBadRequest)
		return
	}

	existingDNIs, err := h.repo.FindAllDNIs()
	if err != nil {
		http.Error(w, "Error al verificar abanderados existentes", http.StatusInternalServerError)
		return
	}
	seenDNIs := make(map[string]bool, len(existingDNIs))
	for _, dni := range existingDNIs {
		seenDNIs[dni] = true
	}

	// Órdenes ya ocupados: el N° del archivo se usa si está libre y, si no,
	// se reasigna al siguiente número disponible.
	usedOrders := make(map[int]bool)
	maxOrder := 0
	orders, err := h.repo.FindAllOrders()
	if err != nil {
		http.Error(w, "Error al verificar el orden de subida", http.StatusInternalServerError)
		return
	}
	for _, order := range orders {
		usedOrders[order] = true
		if order > maxOrder {
			maxOrder = order
		}
	}

	// El formato lo decide el encabezado (4 columnas = plantilla nueva con N°).
	// Si el encabezado quedó viejo pero la primera fila de datos trae 4
	// columnas, también se toma el formato nuevo en vez de mezclar las lecturas.
	hasOrderCol := len(rows[0]) >= 4
	if !hasOrderCol {
		for _, row := range rows[1:] {
			if isEmptyRow(row) {
				continue
			}
			if len(row) >= 4 {
				hasOrderCol = true
			}
			break
		}
	}
	requiredCols := 3
	columnsHint := "A = Nombre y apellido, B = DNI, C = Curso"
	if hasOrderCol {
		requiredCols = 4
		columnsHint = "A = N°, B = Apellido y nombre, C = DNI, D = Curso"
	}

	var successCount int
	var errorMessages []string

	for i, row := range rows {
		if i == 0 { // La fila 1 es el encabezado.
			continue
		}
		if isEmptyRow(row) { // Filas separadoras: no son un error.
			continue
		}
		if len(row) < requiredCols {
			errorMessages = append(errorMessages,
				fmt.Sprintf("Fila %d: Faltan columnas (se esperan %d: %s)", i+1, requiredCols, columnsHint))
			continue
		}

		var order int
		var name, dni, curso string
		if hasOrderCol {
			var err error
			order, err = strconv.Atoi(strings.TrimSpace(row[0]))
			if err != nil || order < 1 {
				errorMessages = append(errorMessages, fmt.Sprintf("Fila %d: El N° debe ser un número mayor a 0", i+1))
				continue
			}
			name = strings.TrimSpace(row[1])
			dni = strings.TrimSpace(row[2])
			curso = strings.TrimSpace(row[3])
		} else {
			// Planillas viejas sin N°: se numeran en orden de fila.
			order = maxOrder + 1
			name = strings.TrimSpace(row[0])
			dni = strings.TrimSpace(row[1])
			curso = strings.TrimSpace(row[2])
		}

		if name == "" || dni == "" || curso == "" {
			errorMessages = append(errorMessages, fmt.Sprintf("Fila %d: Faltan campos obligatorios", i+1))
			continue
		}

		if seenDNIs[dni] {
			errorMessages = append(errorMessages, fmt.Sprintf("Fila %d: El DNI %s ya está cargado, se omitió", i+1, dni))
			continue
		}
		seenDNIs[dni] = true

		// Si el N° pedido está ocupado, se reasigna al siguiente libre.
		for usedOrders[order] {
			order++
		}
		usedOrders[order] = true

		abanderado := models.Abanderado{Name: name, DNI: dni, Curso: curso, Order: order}
		if err := h.repo.Create(&abanderado); err != nil {
			delete(usedOrders, order) // No consumió número: el siguiente reutiliza este.
			errorMessages = append(errorMessages, fmt.Sprintf("Fila %d: Error al crear abanderado: %v", i+1, err))
			continue
		}
		if order > maxOrder {
			maxOrder = order
		}

		successCount++
	}

	// Los errores siempre viajan como lista, nunca null.
	if errorMessages == nil {
		errorMessages = []string{}
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"success": successCount,
		"errors":  errorMessages,
	})
}

// DeleteAbanderado handles DELETE /api/admin/abanderados/{id}.
func (h *AbanderadoHandler) DeleteAbanderado(w http.ResponseWriter, r *http.Request) {
	id, err := primitive.ObjectIDFromHex(mux.Vars(r)["id"])
	if err != nil {
		http.Error(w, "ID inválido", http.StatusBadRequest)
		return
	}

	if err := h.repo.Delete(id); err != nil {
		if errors.Is(err, mongo.ErrNoDocuments) {
			http.Error(w, "Abanderado no encontrado", http.StatusNotFound)
			return
		}
		http.Error(w, "Error al eliminar abanderado", http.StatusInternalServerError)
		return
	}

	w.WriteHeader(http.StatusNoContent)
}
