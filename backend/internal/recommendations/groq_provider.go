package recommendations

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// defaultGroqBaseURL es la URL oficial de la API compatible con OpenAI. Como
// en TMDB, no es una variable de entorno: los tests la sustituyen con un
// httptest.Server mediante newGroqProvider.
const defaultGroqBaseURL = "https://api.groq.com/openai/v1"

const (
	groqTimeout = 30 * time.Second

	// maxCompletionTokens acota la salida. openai/gpt-oss-20b es un modelo de
	// razonamiento: la documentación no aclara si los tokens de razonamiento
	// cuentan dentro de este límite, así que se deja holgado y se baja el
	// esfuerzo de razonamiento (reasoningEffort). Si en una prueba real la
	// respuesta llega truncada (finish_reason "length"), subir este valor.
	maxCompletionTokens = 1024
	reasoningEffort     = "low"

	jsonSchemaName = "movie_recommendation"

	// maxResponseBytes acota cuánto se lee de una respuesta exitosa.
	maxResponseBytes = 1 << 20
	// maxErrorBodyBytes acota cuánto se lee de una respuesta de error.
	maxErrorBodyBytes = 64 << 10
	maxDetailRunes    = 200

	// redactedPlaceholder reemplaza a la API key si llegara a aparecer en un
	// Detail (ver sanitizeDetail).
	redactedPlaceholder = "[redacted]"

	// maxRetryAfter es solo una guarda contra desbordar time.Duration con un
	// valor absurdo del header; la política de espera real la decide el
	// Processor.
	maxRetryAfter = 24 * time.Hour
)

// ProviderError es el error tipado de la frontera con Groq. Permite al
// Processor decidir qué hacer sin conocer detalles del proveedor.
//
// Error() devuelve solo un texto fijo y seguro. Detail contiene información
// interna (mensaje de error de Groq, causa de red, regla de validación
// incumplida) pensada únicamente para logs: nunca debe copiarse a un
// mensaje que llegue al cliente. La API key no aparece en ninguno de los dos.
type ProviderError struct {
	// Retryable indica si reintentar tiene sentido: fallos temporales
	// (429, 5xx, red, timeout) o una salida inválida del modelo. Un error
	// definitivo (4xx de configuración o de request) devuelve false.
	Retryable bool
	// RetryAfter es la espera indicada por Groq en el header Retry-After
	// (solo se interpreta en 429). Cero significa "no informada".
	RetryAfter time.Duration
	// StatusCode es el status HTTP recibido, o 0 si no hubo respuesta HTTP
	// (red, timeout) o esta fue exitosa pero inválida.
	StatusCode int
	Reason     string
	Detail     string
}

func (e *ProviderError) Error() string {
	return "proveedor de IA: " + e.Reason
}

type GroqProvider struct {
	httpClient *http.Client
	baseURL    string
	apiKey     string
	model      string
}

func NewGroqProvider(apiKey, model string) *GroqProvider {
	return newGroqProvider(apiKey, model, defaultGroqBaseURL, newHTTPClient(groqTimeout))
}

// NewGroqProviderWithBaseURL apunta el proveedor a otra URL base. Existe SOLO
// para pruebas con un servidor de Groq falso (ver docker-compose.fake.yml); en
// uso real siempre se usa NewGroqProvider.
func NewGroqProviderWithBaseURL(apiKey, model, baseURL string) *GroqProvider {
	return newGroqProvider(apiKey, model, strings.TrimRight(baseURL, "/"), newHTTPClient(groqTimeout))
}

// newHTTPClient es el cliente con la política de producción; los tests lo
// reutilizan cambiando solo el timeout, para ejercitar la misma política.
func newHTTPClient(timeout time.Duration) *http.Client {
	return &http.Client{
		Timeout: timeout,
		// Una API JSON no debería redirigir: una redirección se trata como
		// respuesta no exitosa en vez de reenviar el POST a otro destino.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

func newGroqProvider(apiKey, model, baseURL string, client *http.Client) *GroqProvider {
	return &GroqProvider{httpClient: client, baseURL: baseURL, apiKey: apiKey, model: model}
}

// Suggest pide al modelo una película basada en los likes y devuelve la
// propuesta ya validada en forma y rango.
//
// IMPORTANTE: Suggest NO garantiza que la película sugerida no esté entre
// los likes. El prompt se lo pide al modelo, pero es solo una instrucción,
// no un control. La garantía real se aplica después, al resolver la
// película contra TMDB y comparar tmdb_movie_id con el de los likes: una
// comparación por título no sería fiable (los títulos de likes vienen del
// cliente y pueden estar localizados).
//
// Errores posibles:
//   - ErrNoLikes: no hay likes utilizables (no se llama a Groq).
//   - el error de contexto (context.Canceled / DeadlineExceeded) si el ctx
//     del llamador terminó: no es un fallo del proveedor.
//   - *ProviderError en cualquier otro caso.
func (p *GroqProvider) Suggest(ctx context.Context, input SuggestionInput) (Suggestion, error) {
	system, user, err := buildPrompt(input)
	if err != nil {
		return Suggestion{}, err
	}

	content, err := p.complete(ctx, system, user, jsonSchemaName, suggestionSchema)
	if err != nil {
		return Suggestion{}, p.sanitizeError(err)
	}

	suggestion, err := parseSuggestion(content)
	if err != nil {
		return Suggestion{}, p.sanitizeError(&ProviderError{
			Retryable: true,
			Reason:    "salida inválida del modelo",
			Detail:    err.Error(),
		})
	}
	return suggestion, nil
}

// sanitizeError es el único punto por el que sale un *ProviderError de
// Suggest: limpia su Detail con sanitizeDetail. Los demás errores (contexto,
// ErrNoLikes) no llevan Detail y se devuelven tal cual.
func (p *GroqProvider) sanitizeError(err error) error {
	var perr *ProviderError
	if errors.As(err, &perr) {
		perr.Detail = p.sanitizeDetail(perr.Detail)
	}
	return err
}

// sanitizeDetail protege el Detail, que se construye con contenido externo
// (mensaje de error de Groq, errores de red, etc.) y va a los logs:
//  1. reemplaza toda aparición exacta de la API key por "[redacted]";
//  2. recién después lo trunca a maxDetailRunes. El orden importa: si se
//     truncara primero, el corte podría dejar un fragmento de la key que la
//     redacción por coincidencia exacta ya no detectaría.
//
// Solo cubre la coincidencia exacta de la key: no detecta versiones
// codificadas o partidas por el propio proveedor.
func (p *GroqProvider) sanitizeDetail(detail string) string {
	// Con una key vacía ReplaceAll intercalaría el placeholder entre cada
	// carácter, así que se omite.
	if p.apiKey != "" {
		detail = strings.ReplaceAll(detail, p.apiKey, redactedPlaceholder)
	}
	if utf8.RuneCountInString(detail) > maxDetailRunes {
		detail = string([]rune(detail)[:maxDetailRunes])
	}
	return detail
}

type groqMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type groqJSONSchema struct {
	Name   string          `json:"name"`
	Strict bool            `json:"strict"`
	Schema json.RawMessage `json:"schema"`
}

type groqResponseFormat struct {
	Type       string         `json:"type"`
	JSONSchema groqJSONSchema `json:"json_schema"`
}

type groqRequest struct {
	Model               string             `json:"model"`
	Messages            []groqMessage      `json:"messages"`
	ResponseFormat      groqResponseFormat `json:"response_format"`
	MaxCompletionTokens int                `json:"max_completion_tokens"`
	ReasoningEffort     string             `json:"reasoning_effort"`
	Stream              bool               `json:"stream"`
}

// groqResponse solo declara lo que se lee; los campos desconocidos se
// ignoran a propósito (la respuesta es del proveedor, no un contrato
// nuestro). La validación estricta se aplica al content del modelo.
type groqResponse struct {
	Choices []struct {
		Message struct {
			Content string `json:"content"`
		} `json:"message"`
		FinishReason string `json:"finish_reason"`
	} `json:"choices"`
}

type groqErrorBody struct {
	Error struct {
		Message string `json:"message"`
	} `json:"error"`
}

// complete hace la llamada HTTP con el esquema estricto indicado y devuelve el
// content del primer choice.
func (p *GroqProvider) complete(ctx context.Context, system, user, schemaName string, schema json.RawMessage) (string, error) {
	body, err := json.Marshal(groqRequest{
		Model: p.model,
		Messages: []groqMessage{
			{Role: "system", Content: system},
			{Role: "user", Content: user},
		},
		ResponseFormat: groqResponseFormat{
			Type: "json_schema",
			JSONSchema: groqJSONSchema{
				Name:   schemaName,
				Strict: true,
				Schema: schema,
			},
		},
		MaxCompletionTokens: maxCompletionTokens,
		ReasoningEffort:     reasoningEffort,
		Stream:              false,
	})
	if err != nil {
		return "", &ProviderError{Reason: "no se pudo construir la solicitud", Detail: err.Error()}
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.baseURL+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		return "", &ProviderError{Reason: "no se pudo construir la solicitud", Detail: err.Error()}
	}
	req.Header.Set("Authorization", "Bearer "+p.apiKey)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")

	resp, err := p.httpClient.Do(req)
	if err != nil {
		// Si terminó el contexto del llamador (shutdown, deadline propio),
		// no es un fallo del proveedor: se propaga tal cual para que el
		// Processor no lo cuente como intento fallido. Un timeout del
		// propio http.Client sí llega como ProviderError retryable.
		if ctxErr := ctx.Err(); ctxErr != nil {
			return "", ctxErr
		}
		return "", &ProviderError{Retryable: true, Reason: "fallo de red o timeout", Detail: err.Error()}
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", classifyHTTPError(resp)
	}

	var parsed groqResponse
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxResponseBytes)).Decode(&parsed); err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return "", ctxErr
		}
		return "", &ProviderError{Retryable: true, Reason: "respuesta con formato inesperado", Detail: err.Error()}
	}
	if len(parsed.Choices) == 0 {
		return "", &ProviderError{Retryable: true, Reason: "respuesta con formato inesperado", Detail: "choices vacío"}
	}
	choice := parsed.Choices[0]
	if choice.FinishReason == "length" {
		return "", &ProviderError{Retryable: true, Reason: "respuesta truncada", Detail: "finish_reason=length"}
	}
	if strings.TrimSpace(choice.Message.Content) == "" {
		return "", &ProviderError{Retryable: true, Reason: "respuesta con formato inesperado", Detail: "content vacío"}
	}
	return choice.Message.Content, nil
}

// classifyHTTPError clasifica una respuesta no 2xx. Se basa en los códigos
// documentados por Groq:
//   - 429 (rate limit), 498 (capacidad del flex tier) y cualquier 5xx: temporales.
//   - el resto (400, 401, 403, 404, 413, 422, 424, 499, 3xx…): definitivos,
//     reintentar el mismo request no lo arregla (credenciales, modelo,
//     request mal formado).
//
// Retry-After solo está documentado para 429, en segundos: solo ahí se lee.
func classifyHTTPError(resp *http.Response) *ProviderError {
	status := resp.StatusCode
	retryable := status == http.StatusTooManyRequests || status == 498 || status >= 500

	perr := &ProviderError{
		Retryable:  retryable,
		StatusCode: status,
		Reason:     "respuesta HTTP " + strconv.Itoa(status),
		Detail:     readErrorMessage(resp.Body),
	}
	if status == http.StatusTooManyRequests {
		perr.RetryAfter = parseRetryAfter(resp.Header.Get("Retry-After"))
	}
	return perr
}

// parseRetryAfter interpreta solo el formato documentado por Groq (entero
// de segundos no negativo). Cualquier otra cosa (ausente, fecha HTTP,
// negativo, texto) se trata como "no informado" en vez de adivinar.
func parseRetryAfter(value string) time.Duration {
	seconds, err := strconv.ParseUint(strings.TrimSpace(value), 10, 64)
	if err != nil {
		return 0
	}
	// Se compara en segundos antes de multiplicar para no desbordar Duration.
	if seconds > uint64(maxRetryAfter/time.Second) {
		return maxRetryAfter
	}
	return time.Duration(seconds) * time.Second
}

// readErrorMessage extrae error.message del cuerpo de error de Groq para
// los logs. Lee como máximo maxErrorBodyBytes; el recorte a maxDetailRunes
// y la redacción de la API key los aplica sanitizeDetail. Devuelve "" si el
// cuerpo no tiene esa forma.
func readErrorMessage(body io.Reader) string {
	var parsed groqErrorBody
	if err := json.NewDecoder(io.LimitReader(body, maxErrorBodyBytes)).Decode(&parsed); err != nil {
		return ""
	}
	return strings.TrimSpace(parsed.Error.Message)
}
