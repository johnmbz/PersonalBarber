package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math/big"
	"os"
	"strings"
	"time"

	"github.com/aws/aws-lambda-go/events"
	"github.com/aws/aws-lambda-go/lambda"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

type Customer struct {
	FirstName string `bson:"firstName" json:"firstName"`
	LastName  string `bson:"lastName" json:"lastName"`
	Email     string `bson:"email" json:"email"`
	Phone     string `bson:"phone" json:"phone"`
	City      string `bson:"city" json:"city"`
	Address   string `bson:"address" json:"address"`
}

// PayloadItem — el frontend envía el id como número (int64) igual que en MongoDB
type PayloadItem struct {
	ID  int64 `json:"id"`
	Qty int   `json:"qty"`
}

type Payload struct {
	Customer       Customer      `json:"customer"`
	Items          []PayloadItem `json:"items"`
	PaymentMethod  string        `json:"paymentMethod"`
	ShippingMethod string        `json:"shippingMethod"`
	// NOTA: shippingCost del frontend se IGNORA — siempre se calcula en servidor
}

// Product — ID es int64 igual que en get_catalog
type Product struct {
	ID       int64       `bson:"id"`
	Name     string      `bson:"name"`
	Price    interface{} `bson:"price"`
	Stock    int         `bson:"stock"`
	IsActive *bool       `bson:"is_active,omitempty"`
}

type Order struct {
	ID             string    `bson:"id" json:"id"`
	Customer       Customer  `bson:"customer" json:"customer"`
	Items          []bson.M  `bson:"items" json:"items"`
	Subtotal       float64   `bson:"subtotal" json:"subtotal"`
	SubtotalFormat string    `bson:"subtotal_format" json:"subtotal_format"`
	ShippingCost   float64   `bson:"shippingCost" json:"shippingCost"`
	ShippingFormat string    `bson:"shipping_format" json:"shipping_format"`
	ShippingMethod string    `bson:"shippingMethod" json:"shippingMethod"`
	Total          float64   `bson:"total" json:"total"`
	TotalFormat    string    `bson:"total_format" json:"total_format"`
	PaymentMethod  string    `bson:"paymentMethod" json:"paymentMethod"`
	Status         string    `bson:"status" json:"status"`
	ClientIP       string    `bson:"clientIp,omitempty" json:"clientIp,omitempty"`
	CreatedAt      time.Time `bson:"createdAt" json:"createdAt"`
	OrderToken     string    `bson:"orderToken" json:"orderToken"`
	// Campos para integración Wompi (se llenan después)
	WompiTransactionID string `bson:"wompiTransactionId,omitempty" json:"wompiTransactionId,omitempty"`
	WompiStatus        string `bson:"wompiStatus,omitempty" json:"wompiStatus,omitempty"`
}

// Configura CORS
func corsHeaders() map[string]string {
	return map[string]string{
		"Access-Control-Allow-Origin":  "*",
		"Access-Control-Allow-Headers": "Content-Type",
		"Access-Control-Allow-Methods": "POST, OPTIONS",
		"Content-Type":                 "application/json",
	}
}

// Parsear el string con formato "$15.000 COP" a número
// Dependiendo de cómo lo tengan en DB, pero vamos a asumir que podría estar limpio o sucio
func parsePrice(v interface{}) float64 {
	switch val := v.(type) {
	case float64:
		return val
	case int32:
		return float64(val)
	case int64:
		return float64(val)
	case string:
		// Remover signos $ , puntos y espacios
		s := strings.ReplaceAll(val, "$", "")
		s = strings.ReplaceAll(s, ".", "")
		s = strings.ReplaceAll(s, " COP", "")
		s = strings.TrimSpace(s)
		var num float64
		fmt.Sscanf(s, "%f", &num)
		return num
	default:
		return 0
	}
}

func formatNumberIntl(num float64) string {
	s := fmt.Sprintf("%.0f", num)
	n := len(s)
	if n <= 3 {
		return s
	}
	var res []string
	for i := n; i > 0; i -= 3 {
		if i-3 >= 0 {
			res = append([]string{s[i-3 : i]}, res...)
		} else {
			res = append([]string{s[0:i]}, res...)
		}
	}
	return strings.Join(res, ".")
}

func getClientIP(req events.APIGatewayProxyRequest) string {
	for k, v := range req.Headers {
		if strings.EqualFold(k, "x-nf-client-connection-ip") && strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	if strings.TrimSpace(req.RequestContext.Identity.SourceIP) != "" {
		return strings.TrimSpace(req.RequestContext.Identity.SourceIP)
	}
	for k, v := range req.Headers {
		if strings.EqualFold(k, "x-forwarded-for") && strings.TrimSpace(v) != "" {
			parts := strings.Split(v, ",")
			return strings.TrimSpace(parts[len(parts)-1])
		}
	}
	return "desconocida"
}

// validateOrderPayload valida límites de longitud e integridad básica del payload
func validateOrderPayload(body Payload) error {
	if len(body.Items) == 0 {
		return fmt.Errorf("El carrito está vacío.")
	}
	if len(body.Items) > 50 {
		return fmt.Errorf("El pedido excede el límite máximo de ítems permitidos.")
	}
	if len(body.Customer.FirstName) > 100 || len(body.Customer.LastName) > 100 ||
		len(body.Customer.Email) > 150 || len(body.Customer.Phone) > 30 ||
		len(body.Customer.City) > 100 || len(body.Customer.Address) > 250 ||
		len(body.PaymentMethod) > 50 || len(body.ShippingMethod) > 50 {
		return fmt.Errorf("Uno o más campos exceden la longitud máxima permitida.")
	}
	return nil
}

// aggregateAndValidateItems unifica ítems duplicados, valida stock disponible y calcula el subtotal oficial
func aggregateAndValidateItems(reqItems []PayloadItem, foundProducts []Product) ([]bson.M, float64, error) {
	var orderedIDs []int64
	qtyByID := make(map[int64]int)

	for _, item := range reqItems {
		if item.ID <= 0 || item.Qty <= 0 {
			continue
		}
		if item.Qty > 1000 {
			return nil, 0, fmt.Errorf("Cantidad inválida solicitada.")
		}
		if _, exists := qtyByID[item.ID]; !exists {
			orderedIDs = append(orderedIDs, item.ID)
		}
		qtyByID[item.ID] += item.Qty
	}

	var total float64
	var finalItems []bson.M

	for _, id := range orderedIDs {
		qty := qtyByID[id]
		var matched *Product
		for i := range foundProducts {
			if foundProducts[i].ID == id {
				matched = &foundProducts[i]
				break
			}
		}
		if matched == nil {
			continue
		}
		if matched.IsActive != nil && !*matched.IsActive {
			return nil, 0, fmt.Errorf("El producto %q no se encuentra disponible.", matched.Name)
		}
		if matched.Stock <= 0 || qty > matched.Stock {
			return nil, 0, fmt.Errorf("Stock insuficiente para %q (disponibles: %d).", matched.Name, matched.Stock)
		}
		price := parsePrice(matched.Price)
		if price <= 0 {
			continue
		}
		lineTotal := price * float64(qty)
		total += lineTotal

		finalItems = append(finalItems, bson.M{
			"id":       matched.ID,
			"name":     matched.Name,
			"qty":      qty,
			"price":    price,
			"subtotal": lineTotal,
		})
	}

	if total == 0 || len(finalItems) == 0 {
		return nil, 0, fmt.Errorf("Productos inválidos o agotados")
	}
	return finalItems, total, nil
}

// calculateShippingCost determina el costo de envío SIEMPRE en el servidor.
// NUNCA confía en valores enviados desde el frontend.
// Política Comercial PersonalBarber: Envío 100% GRATIS a todo Colombia ($0 COP).
// El método de envío se preserva en la orden exclusivamente para logística y despacho.
func calculateShippingCost(shippingMethod string) float64 {
	// Costo de envío absorbido completamente por PersonalBarber
	return 0
}

// generateOrderID genera un ID de orden con crypto/rand en vez de math/rand
func generateOrderID() string {
	n, err := rand.Int(rand.Reader, big.NewInt(90000))
	if err != nil {
		// Fallback ultra-seguro usando timestamp
		return fmt.Sprintf("ORD-%d", time.Now().UnixNano()%90000+10000)
	}
	return fmt.Sprintf("ORD-%d", n.Int64()+10000)
}

// generateOrderToken genera un token criptográfico seguro para autorizar consultas de la orden
func generateOrderToken() string {
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		return fmt.Sprintf("%x", time.Now().UnixNano())
	}
	return hex.EncodeToString(b)
}

func handler(ctx context.Context, request events.APIGatewayProxyRequest) (events.APIGatewayProxyResponse, error) {
	// Preflight options request (CORS)
	if request.HTTPMethod == "OPTIONS" {
		return events.APIGatewayProxyResponse{
			StatusCode: 200,
			Headers:    corsHeaders(),
			Body:       "OK",
		}, nil
	}

	// 1. Parsear el Payload
	var body Payload
	if err := json.Unmarshal([]byte(request.Body), &body); err != nil {
		return events.APIGatewayProxyResponse{StatusCode: 400, Headers: corsHeaders(), Body: `{"error": "JSON Inválido"}`}, nil
	}

	if err := validateOrderPayload(body); err != nil {
		resErr, _ := json.Marshal(map[string]string{"error": err.Error()})
		return events.APIGatewayProxyResponse{StatusCode: 400, Headers: corsHeaders(), Body: string(resErr)}, nil
	}

	// 2. Conectar a MongoDB
	uri := os.Getenv("MONGODB_URI")
	if uri == "" {
		return events.APIGatewayProxyResponse{StatusCode: 500, Headers: corsHeaders(), Body: `{"error": "Falta MONGODB_URI"}`}, nil
	}

	client, err := mongo.Connect(options.Client().ApplyURI(uri))
	if err != nil {
		fmt.Printf("[CREATE_ORDER ERROR] MongoDB connect: %v\n", err)
		return events.APIGatewayProxyResponse{StatusCode: 500, Headers: corsHeaders(), Body: `{"error": "Error interno de conexión"}`}, nil
	}
	defer client.Disconnect(ctx)

	db := client.Database("personalbarber")
	productsColl := db.Collection("products")

	// 3. Extraer IDs de productos y buscar precios oficiales en MongoDB
	// Los IDs son int64 — igual que en la colección products
	var ids []int64
	for _, reqItem := range body.Items {
		if reqItem.ID > 0 && reqItem.Qty > 0 {
			ids = append(ids, reqItem.ID)
		}
	}

	if len(ids) == 0 {
		return events.APIGatewayProxyResponse{StatusCode: 400, Headers: corsHeaders(), Body: `{"error": "El carrito está vacío o los IDs son inválidos"}`}, nil
	}

	filter := bson.M{"id": bson.M{"$in": ids}}
	cursor, err := productsColl.Find(ctx, filter)
	if err != nil {
		fmt.Printf("[CREATE_ORDER ERROR] Find products: %v\n", err)
		return events.APIGatewayProxyResponse{StatusCode: 500, Headers: corsHeaders(), Body: `{"error": "Fallo al consultar BBDD"}`}, nil
	}
	defer cursor.Close(ctx)

	var foundProducts []Product
	if err := cursor.All(ctx, &foundProducts); err != nil {
		fmt.Printf("[CREATE_ORDER ERROR] Decode products: %v\n", err)
		return events.APIGatewayProxyResponse{StatusCode: 500, Headers: corsHeaders(), Body: `{"error": "Error leyendo productos"}`}, nil
	}

	// 4. Crear el cálculo cruzado y validar stock disponible
	finalItems, total, err := aggregateAndValidateItems(body.Items, foundProducts)
	if err != nil {
		resErr, _ := json.Marshal(map[string]string{"error": err.Error()})
		return events.APIGatewayProxyResponse{StatusCode: 400, Headers: corsHeaders(), Body: string(resErr)}, nil
	}

	// 4.1 Calcular costo de envío SIEMPRE en el servidor — NUNCA confiar en el frontend
	shippingCost := calculateShippingCost(body.ShippingMethod)
	subtotal := total
	grandTotal := subtotal + shippingCost

	// 5. Crear Orden con ID criptográficamente seguro
	orderID := generateOrderID()

	newOrder := Order{
		ID:             orderID,
		Customer:       body.Customer,
		Items:          finalItems,
		Subtotal:       subtotal,
		SubtotalFormat: formatNumberIntl(subtotal),
		ShippingCost:   shippingCost,
		ShippingFormat: formatNumberIntl(shippingCost),
		ShippingMethod: body.ShippingMethod,
		Total:          grandTotal,
		TotalFormat:    formatNumberIntl(grandTotal),
		PaymentMethod:  body.PaymentMethod,
		Status:         "PENDING",
		ClientIP:       getClientIP(request),
		CreatedAt:      time.Now(),
		OrderToken:     generateOrderToken(),
	}

	// 6. Guardar en Colección
	ordersColl := db.Collection("orders")
	_, err = ordersColl.InsertOne(ctx, newOrder)
	if err != nil {
		return events.APIGatewayProxyResponse{StatusCode: 500, Headers: corsHeaders(), Body: `{"error": "No se guardó la orden"}`}, nil
	}

	// 7. Retornar éxito con total recalculado
	resBytes, _ := json.Marshal(map[string]interface{}{
		"ok":    true,
		"order": newOrder,
	})

	return events.APIGatewayProxyResponse{
		StatusCode: 200,
		Headers:    corsHeaders(),
		Body:       string(resBytes),
	}, nil
}

func main() {
	lambda.Start(handler)
}
