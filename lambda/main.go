// Command lambda is the SCP Foundation chat API behind API Gateway.
package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"time"

	"github.com/aws/aws-lambda-go/lambda"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/secretsmanager"
)

func main() {
	cfg, err := config.LoadDefaultConfig(context.Background(), config.WithRegion("us-east-2"))
	if err != nil {
		log.Fatalf("load AWS config: %v", err)
	}
	secrets := secretsmanager.NewFromConfig(cfg)
	openAIKey := &secretCache{fetch: func(ctx context.Context) (string, error) {
		out, err := secrets.GetSecretValue(ctx, &secretsmanager.GetSecretValueInput{
			SecretId:     aws.String("openaikey"),
			VersionStage: aws.String("AWSCURRENT"),
		})
		if err != nil {
			return "", err
		}
		return aws.ToString(out.SecretString), nil
	}}
	openAI := &openAIClient{
		baseURL:      openAIDefaultBaseURL,
		apiKey:       openAIKey.get,
		httpClient:   &http.Client{Timeout: 10 * time.Minute},
		initialDelay: defaultInitialBackoff,
		maxDelay:     defaultMaxBackoff,
	}
	turso := tursoLogger{url: os.Getenv("TURSO_URL"), token: os.Getenv("TURSO_AUTH_TOKEN"), httpClient: &http.Client{}}
	service := chatService{complete: openAI.complete, log: turso.log}
	lambda.Start(chatHandler{callModel: service.reply}.handle)
}
