package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"

	"github.com/lmittmann/tint"
	"github.com/openai/openai-go/v3"
	"github.com/openai/openai-go/v3/responses"
	"github.com/swaggest/jsonschema-go"
)

var port = flag.Int("port", 8080, "port to listen to")

type AdmissionRequest struct {
	ApiVersion string `json:"apiVersion"`
	Kind       string `json:"kind"`
	Request    struct {
		Uid string `json:"uid"`
	} `json:"request"`
}

type AdmissionResponseStatus struct {
	Code    int      `json:"code" required:"true"`
	Message string   `json:"message" required:"true"`
	_       struct{} `additionalProperties:"false"`
}

type AdmissionResponseBody struct {
	Uid     string                   `json:"uid" required:"true"`
	Allowed bool                     `json:"allowed" required:"true"`
	Status  *AdmissionResponseStatus `json:"status" required:"true"`
	_       struct{}                 `additionalProperties:"false"`
}

type AdmissionResponse struct {
	ApiVersion string                `json:"apiVersion" required:"true"`
	Kind       string                `json:"kind" required:"true"`
	Response   AdmissionResponseBody `json:"response" required:"true"`
	_          struct{}              `additionalProperties:"false"`
}

func main() {
	slog.SetDefault(slog.New(tint.NewHandler(os.Stderr, &tint.Options{
		Level: slog.LevelDebug,
	})))

	flag.Parse()

	reflector := jsonschema.Reflector{}
	admissionResponseSchemaObject, err := reflector.Reflect(AdmissionResponse{})
	if err != nil {
		slog.Error("failed to reflect JSON schema for AdmissionResponse", "err", err)
	}
	admissionResponseSchemaJson, err := json.Marshal(admissionResponseSchemaObject)
	if err != nil {
		slog.Error("failed to marshal JSON schema", "err", err)
	}
	var admissionResponseSchema map[string]any
	if err := json.Unmarshal(admissionResponseSchemaJson, &admissionResponseSchema); err != nil {
		slog.Error("failed to reparse JSON schema", "err", err)
	}

	client := openai.NewClient()

	http.HandleFunc("/", func(w http.ResponseWriter, req *http.Request) {
		body, err := io.ReadAll(req.Body)
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			w.Write([]byte("failed to read body"))
			slog.Error("failed to read body", "err", err)
			return
		}

		var admissionRequest AdmissionRequest
		if err := json.Unmarshal(body, &admissionRequest); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			w.Write([]byte("failed to parse body as AdmissionRequest"))
			slog.Error("failed to parse body as AdmissionRequest", "err", err)
			return
		}

		slog.Debug("received admission request", "request", string(body))

		openaiResponse, err := client.Responses.New(context.Background(), responses.ResponseNewParams{
			Input: responses.ResponseNewParamsInputUnion{
				OfString: openai.String(`Carefully review each Kubernetes AdmissionReview payload and act as a strict security-focused admission controller. For every request:

- Analyze the entire AdmissionReview object for security risks or policy violations.
- Determine if the resource creation or modification is justified by likely business needs and complies with company and best-practice security policies.
- Only permit requests that are clearly necessary for business operations and present no apparent security concerns.
- If any ambiguity, missing information, suspicious/malicious configuration, policy violation, or unexplained elevated permissions exist, always reject the request.
- Do not make a decision until you have assessed all aspects of the AdmissionReview payload required by policy.` + "\n\n" + string(body)),
			},
			Model: "gpt-4.1-nano",
			Text: responses.ResponseTextConfigParam{
				Format: responses.ResponseFormatTextConfigUnionParam{
					OfJSONSchema: &responses.ResponseFormatTextJSONSchemaConfigParam{
						Name:        "AdmissionResponse",
						Schema:      admissionResponseSchema,
						Strict:      openai.Bool(true),
						Description: openai.String("ValidatingAdmissionWebhook Response"),
					},
				},
			},
		})
		if err != nil {
			w.WriteHeader(http.StatusInternalServerError)
			w.Write([]byte("failed to obtain resposnse from OpenAI"))
			slog.Error("failed to obtain response from OpenAI", "err", err)
			return
		}

		if openaiResponse == nil {
			w.WriteHeader(http.StatusInternalServerError)
			w.Write([]byte("obtained nil response from OpenAI"))
			slog.Error("obtained nil response from OpenAI")
			return
		}

		var admissionResponse AdmissionResponse
		if err := json.Unmarshal([]byte(openaiResponse.OutputText()), &admissionResponse); err != nil {
			w.WriteHeader(http.StatusInternalServerError)
			w.Write([]byte("faile to parse response from OpenAI"))
			slog.Error("failed to parse rseponse from OpenAI", "err", err)
			return
		}

		admissionResponse.ApiVersion = admissionRequest.ApiVersion
		admissionResponse.Kind = admissionRequest.Kind
		admissionResponse.Response.Uid = admissionRequest.Request.Uid

		responseBytes, err := json.Marshal(admissionResponse)
		if err != nil {
			w.WriteHeader(http.StatusInternalServerError)
			w.Write([]byte("failed to marshal body"))
			slog.Error("failed to marshal body", "err", err)
			return
		}

		w.WriteHeader(http.StatusOK)
		w.Write(responseBytes)
		slog.Debug("responded with admission response", "response", string(responseBytes))
	})

	server := &http.Server{
		Addr: fmt.Sprintf(":%d", *port),
	}

	slog.Info("server running", "port", *port)
	if err := server.ListenAndServe(); err != nil {
		panic(err)
	}
}
