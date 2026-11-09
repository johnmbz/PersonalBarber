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

type Cut struct {
	ID    int64  `json:"id" bson:"id"`
	Image string `json:"image" bson:"image"`
	Style string `json:"style" bson:"style"`
	Alt   string `json:"alt" bson:"alt"`
}

func handler(ctx context.Context, request events.APIGatewayProxyRequest) (events.APIGatewayProxyResponse, error) {
	// 1. Conexión a DB
	uri := os.Getenv("MONGODB_URI")
	if uri == "" {
		return events.APIGatewayProxyResponse{StatusCode: 500, Body: `{"error": "Missing URI"}`}, nil
	}
	client, err := mongo.Connect(options.Client().ApplyURI(uri))
	if err != nil {
		fmt.Printf("[MANAGE_CUTS ERROR] MongoDB connect: %v\n", err)
		return events.APIGatewayProxyResponse{StatusCode: 500, Body: `{"error": "Database connection error"}`}, nil
	}
	defer client.Disconnect(ctx)

	// 2. Verificación de Seguridad Anti-Fuerza Bruta
	ok, _ := auth.VerifyTokenWithRateLimit(ctx, request, client)
	if !ok {
		return events.APIGatewayProxyResponse{
			StatusCode: http.StatusUnauthorized,
			Body:       `{"error": "Unauthorized or IP Blocked"}`,
		}, nil
	}

	collection := client.Database("personalbarber").Collection("cuts")

	switch request.HTTPMethod {
	case "POST": // Create or Update
		var c Cut
		if err := json.Unmarshal([]byte(request.Body), &c); err != nil {
			return events.APIGatewayProxyResponse{StatusCode: 400, Body: `{"error": "Invalid body"}`}, nil
		}

		opts := options.UpdateOne().SetUpsert(true)
		filter := bson.M{"id": c.ID}
		update := bson.M{"$set": c}

		_, err := collection.UpdateOne(ctx, filter, update, opts)
		if err != nil {
			fmt.Printf("[MANAGE_CUTS ERROR] UpdateOne: %v\n", err)
			return events.APIGatewayProxyResponse{StatusCode: 500, Body: `{"error": "Save failed"}`}, nil
		}
		return events.APIGatewayProxyResponse{
			StatusCode: 200,
			Body:       `{"ok": true, "message": "Cut saved successfully"}`,
		}, nil

	case "DELETE": // Delete
		idStr := request.QueryStringParameters["id"]
		var id int64
		fmt.Sscanf(idStr, "%d", &id)

		_, err := collection.DeleteOne(ctx, bson.M{"id": id})
		if err != nil {
			fmt.Printf("[MANAGE_CUTS ERROR] DeleteOne: %v\n", err)
			return events.APIGatewayProxyResponse{StatusCode: 500, Body: `{"error": "Delete failed"}`}, nil
		}
		return events.APIGatewayProxyResponse{
			StatusCode: 200,
			Body:       `{"ok": true, "message": "Cut deleted"}`,
		}, nil

	default:
		return events.APIGatewayProxyResponse{StatusCode: 405, Body: `{"error": "Method not allowed"}`}, nil
	}
}

func main() {
	lambda.Start(handler)
}
