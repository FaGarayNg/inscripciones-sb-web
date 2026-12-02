package repository

import (
	"context"
	"time"

	"servidor-angular/config"
	"servidor-angular/models"

	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/bson/primitive"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"
)

// AbanderadoRepository handles database operations for the abanderados list.
type AbanderadoRepository struct {
	collection *mongo.Collection
}

// NewAbanderadoRepository creates a new abanderado repository.
func NewAbanderadoRepository() *AbanderadoRepository {
	return &AbanderadoRepository{
		collection: config.GetCollection("abanderados"),
	}
}

// FindAll devuelve la lista completa, ordenada por el orden de subida para que
// la lista pública muestre los aspirantes en el mismo orden en que se cargaron.
// Los documentos sin order (anteriores al campo) quedan primero y se desempata
// por nombre.
func (r *AbanderadoRepository) FindAll() ([]models.Abanderado, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	cursor, err := r.collection.Find(ctx, bson.M{}, options.Find().SetSort(bson.D{
		{Key: "order", Value: 1},
		{Key: "name", Value: 1},
	}))
	if err != nil {
		return nil, err
	}
	defer cursor.Close(ctx)

	var abanderados []models.Abanderado
	if err = cursor.All(ctx, &abanderados); err != nil {
		return nil, err
	}

	if abanderados == nil {
		abanderados = []models.Abanderado{}
	}

	return abanderados, nil
}

// FindAllDNIs devuelve los DNI ya cargados, para no duplicar abanderados al
// reimportar una planilla.
func (r *AbanderadoRepository) FindAllDNIs() ([]string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	values, err := r.collection.Distinct(ctx, "dni", bson.M{})
	if err != nil {
		return nil, err
	}

	dnIs := make([]string, 0, len(values))
	for _, value := range values {
		if dni, ok := value.(string); ok {
			dnIs = append(dnIs, dni)
		}
	}

	return dnIs, nil
}

// FindAllOrders devuelve los órdenes de subida ya cargados, para detectar
// conflictos al importar una planilla con la columna N° y reasignar el
// siguiente número libre. Los documentos sin order no aparecen.
func (r *AbanderadoRepository) FindAllOrders() ([]int, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	values, err := r.collection.Distinct(ctx, "order", bson.M{})
	if err != nil {
		return nil, err
	}

	orders := make([]int, 0, len(values))
	for _, value := range values {
		switch n := value.(type) {
		case int:
			orders = append(orders, n)
		case int32:
			orders = append(orders, int(n))
		case int64:
			orders = append(orders, int(n))
		case float64:
			orders = append(orders, int(n))
		}
	}

	return orders, nil
}

// Create inserta un abanderado y le asigna el ID generado por MongoDB.
func (r *AbanderadoRepository) Create(abanderado *models.Abanderado) error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	result, err := r.collection.InsertOne(ctx, abanderado)
	if err != nil {
		return err
	}

	abanderado.ID = result.InsertedID.(primitive.ObjectID)
	return nil
}

// Delete elimina un abanderado por ID.
func (r *AbanderadoRepository) Delete(id primitive.ObjectID) error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	result, err := r.collection.DeleteOne(ctx, bson.M{"_id": id})
	if err != nil {
		return err
	}
	if result.DeletedCount == 0 {
		return mongo.ErrNoDocuments
	}

	return nil
}
