package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"

	"github.com/aws/aws-lambda-go/events"
	"github.com/aws/aws-lambda-go/lambda"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/JohnmaDev/PersonalBarber/backend/pkg/auth"
)

type Reservation struct {
	Nombre    string `json:"nombre" bson:"nombre"`
	Telefono  string `json:"telefono" bson:"telefono"`
	Servicio  string `json:"servicio" bson:"servicio"`
	FechaRaw  string `json:"fechaRaw" bson:"fechaRaw"`
	HoraRaw   string `json:"horaRaw" bson:"horaRaw"`
	Direccion string `json:"direccion" bson:"direccion"`
	Estado    string `json:"estado" bson:"estado"`
}

func handler(ctx context.Context, request events.APIGatewayProxyRequest) (events.APIGatewayProxyResponse, error) {
	// 2. Conexión a DB
	uri := os.Getenv("MONGODB_URI")
	if uri == "" {
		return events.APIGatewayProxyResponse{
			StatusCode: http.StatusInternalServerError,
			Body:       `{"error": "Database configuration missing"}`,
		}, nil
	}

	client, err := mongo.Connect(options.Client().ApplyURI(uri))
	if err != nil {
		fmt.Printf("[LIST_RESERVATIONS ERROR] MongoDB connect: %v\n", err)
		return events.APIGatewayProxyResponse{
			StatusCode: http.StatusInternalServerError,
			Body:       `{"error": "Failed to connect to DB"}`,
		}, nil
	}
	defer client.Disconnect(ctx)

	// 1. Verificación de Seguridad Anti-Fuerza Bruta
	ok, _ := auth.VerifyTokenWithRateLimit(ctx, request, client)
	if !ok {
		return events.APIGatewayProxyResponse{
			StatusCode: http.StatusUnauthorized,
			Body:       `{"error": "Unauthorized or IP Blocked"}`,
		}, nil
	}

	collection := client.Database("personalbarber").Collection("reservations")

	// Consultar todas las reservas (podríamos filtrar por fecha futura en el futuro)
	cursor, err := collection.Find(ctx, bson.M{})
	if err != nil {
		fmt.Printf("[LIST_RESERVATIONS ERROR] Query: %v\n", err)
		return events.APIGatewayProxyResponse{
			StatusCode: http.StatusInternalServerError,
			Body:       `{"error": "Failed to fetch reservations"}`,
		}, nil
	}
	defer cursor.Close(ctx)

	var reservations []Reservation
	if err = cursor.All(ctx, &reservations); err != nil {
		fmt.Printf("[LIST_RESERVATIONS ERROR] Decode: %v\n", err)
		return events.APIGatewayProxyResponse{
			StatusCode: http.StatusInternalServerError,
			Body:       `{"error": "Failed to decode reservations"}`,
		}, nil
	}

	body, _ := json.Marshal(map[string]interface{}{
		"ok":        true,
		"reservas": reservations,
	})

	return events.APIGatewayProxyResponse{
		StatusCode: http.StatusOK,
		Headers: map[string]string{
			"Content-Type": "application/json",
		},
		Body: string(body),
	}, nil
}

func main() {
	lambda.Start(handler)
}
