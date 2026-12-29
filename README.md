# oficina-lambda-auth

## Entrega da Fase 3

- [Vídeo atual — 13min29s](https://youtu.be/hgZPRw7hWeA).
- [Documentação e PDF de entrega](https://github.com/15SOAT-JVGG/oficina-infra-k8s/tree/main/docs/fase3).
- [Diagrama de componentes](https://github.com/15SOAT-JVGG/oficina-infra-k8s/blob/main/docs/fase3/ARQUITETURA.md) e [sequências dos fluxos](https://github.com/15SOAT-JVGG/oficina-infra-k8s/blob/main/docs/fase3/SEQUENCIAS.md).
- [Pipeline Terraform/deploy](https://github.com/15SOAT-JVGG/oficina-lambda-auth/actions/workflows/terraform.yml): Valida Go e Terraform, publica autenticação CPF e Authorizer e reconcilia o Gateway nos ambientes homolog/production.
- [Swagger da API](https://dcs5hfax0e.execute-api.us-east-1.amazonaws.com/q/swagger-ui/) e [roteiro com todos os pipelines](https://github.com/15SOAT-JVGG/oficina-infra-k8s/blob/main/docs/fase3/ROTEIRO-VIDEO.md).

O runtime depende do Learner Lab ativo; documentos, código e vídeo permanecem disponíveis após o encerramento.


Função serverless de autenticação por CPF da **Oficina Mecânica** (FIAP 16SOAT — Tech Challenge Fase 3).
O cliente informa o CPF e recebe o JWT com que consome as rotas protegidas da API (`/v1/me/...`).

A função:

1. valida o CPF (tamanho, dígitos repetidos e dígitos verificadores);
2. pergunta ao serviço de OS, pela rede privada, se existe cliente com aquele CPF e se ele está ativo;
3. emite um JWT RS256 assinado com a mesma chave da API, com o id do cliente em `sub` e o papel
   `CUSTOMER` em `groups`. Para a API o token é indistinguível de um que ela mesma emitiu.

## Branches e ambientes

| Branch | Função |
|---|---|
| `main` | Integração. Protegida: merge somente via Pull Request. |
| `homolog` | Deploy automático em homologação. |
| `production` | Deploy automático em produção. |

## Tecnologias

- Go (runtime customizado `provided.al2023`, binário estático `bootstrap`)
- `aws-lambda-go`, `golang-jwt` (RS256), `net/http` para o serviço de OS
- `log/slog` com saída JSON
- Testes: `go test`, com o serviço de OS simulado por `httptest`

## Arquitetura

```mermaid
flowchart LR
    client([Cliente]) -->|POST /v1/auth/customer| apigw[API Gateway HTTP]
    apigw -->|AWS_PROXY, payload 2.0| lambda[Lambda customer-auth<br/>Go]
    lambda -->|POST /internal/customers/lookup<br/>JWT de serviço, porta 80| nlb[NLB interno]
    nlb --> os[Serviço de OS]
    os --> rds[(PostgreSQL do OS)]
    lambda -. JWT RS256 .-> client
```

A função roda dentro da VPC, nas mesmas subnets do cluster, e só precisa alcançar o NLB interno do OS. Ela não
tem credencial de banco: cada serviço acessa apenas os próprios dados.

A consulta leva um JWT RS256 de um minuto com o papel `AUTH_LAMBDA`, assinado com a chave que a função já usa.
O Authorizer do Gateway só aceita `CUSTOMER`, `ADMIN` e `MECHANIC`; por isso a rota interna não responde pela URL pública.

Estrutura do código:

| Pacote | Papel |
|---|---|
| `cmd/auth` | ponto de entrada: lê a configuração, monta as peças e inicia a Lambda |
| `internal/cpf` | validação e normalização do CPF; o `String()` mascara o número para log |
| `internal/auth` | caso de uso `Authenticate` e as portas `CustomerLookup` e `TokenIssuer` |
| `internal/osapi` | adaptador que consulta o cliente no serviço de OS, com limite de 5 s e sem seguir redirecionamento |
| `internal/token` | emissão do JWT do cliente e do JWT de serviço, e leitura da chave PKCS#8 |
| `internal/handler` | evento do API Gateway, respostas no formato `ApiErrorResponseDto` e log JSON |
| `internal/config` | variáveis de ambiente |

## Contrato

```http
POST /v1/auth/customer
Content-Type: application/json

{"cpf": "529.982.247-25"}
```

| Status | `code` | Quando |
|---|---|---|
| 200 | — | `{"token", "customerId", "role": "CUSTOMER", "expiresIn": 3600}` |
| 400 | `INVALID_REQUEST` | corpo ausente, JSON inválido ou sem `cpf` |
| 400 | `INVALID_CPF` | CPF com tamanho ou dígito verificador inválido |
| 401 | `CUSTOMER_NOT_AUTHORIZED` | CPF sem cadastro **ou** cliente inativo (mesma resposta, de propósito) |
| 500 | `INTERNAL_ERROR` | serviço de OS inalcançável ou falha inesperada; a causa fica só no log |

Cliente inexistente e cliente inativo recebem a mesma resposta: dizer qual dos dois ocorreu permitiria
descobrir, testando CPFs, quem é cliente da oficina. O motivo real fica só no log.

Com o token:

```shell
curl -H "Authorization: Bearer $TOKEN" "$API_URL/v1/me/work-orders"
```

O Swagger da API documenta as rotas `/v1/me/work-orders`.

## Configuração

Tudo chega por variável de ambiente, preenchida pelo Terraform:

| Variável | Obrigatória | Default | Descrição |
|---|---|---|---|
| `OS_BASE_URL` | sim | — | URL `http(s)` do NLB interno do serviço de OS |
| `JWT_PRIVATE_KEY_B64` | sim | — | PEM PKCS#8 em base64; o mesmo par de chaves da API |
| `JWT_ISSUER` | não | `oficina-api` | precisa ser igual ao `JWT_ISSUER` da API |
| `JWT_EXPIRATION_MINUTES` | não | `60` | validade do token do cliente |

Com outra chave ou outro issuer, a função emite tokens que a API recusa com `401`.

## Executando

```shell
go test ./...

CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o build/bootstrap ./cmd/auth
(cd build && zip function.zip bootstrap)   # pacote que a Lambda recebe
```

> Em macOS, se a linkagem com cgo falhar por causa do SDK, rode os testes com `CGO_ENABLED=0`, que é
> também como a função é compilada.

## Logs

Uma linha JSON por evento, com `timestamp`, `level`, `service`, `event` e `requestId` (o id da requisição
do API Gateway, para correlacionar com o access log). O CPF nunca aparece no log; o motivo de uma recusa,
sim (`reason`: `invalid-cpf`, `not-found`, `inactive`, `malformed-request`).

## Infraestrutura e deploy

O Terraform está em [`terraform/`](terraform/), com um state por ambiente
(`oficina-lambda-auth/<ambiente>/terraform.tfstate`). Ele cria:

| Recurso | Descrição |
|---|---|
| `aws_lambda_function` | `oficina-<ambiente>-customer-auth`, `provided.al2023`, dentro da VPC, role `LabRole` |
| `aws_security_group` + regra de saída | Só a porta 80, dentro da VPC, até o serviço de OS. Sem NAT, a função não alcança a internet, e não precisa |
| `aws_cloudwatch_log_group` | `/aws/lambda/oficina-<ambiente>-customer-auth`, retenção de 7 dias |
| `aws_apigatewayv2_integration` + `aws_apigatewayv2_route` | `POST /v1/auth/customer` no API Gateway do ambiente |
| `aws_lambda_permission` | Autoriza só aquele gateway a invocar a função |

A rede vem do state do `oficina-infra-db`; o API Gateway, do state do `oficina-infra-k8s`; e o endereço do OS, do
contrato `oficina/config/v1/<ambiente>/upstream.json`, que o deploy do `oficina-app` publica no S3. A ordem no
ambiente é infraestrutura, `oficina-app` e depois esta função. Sem o contrato, o deploy avisa e o login por CPF só
funciona depois de um novo deploy da função.

### Pipeline

| Evento | O que acontece |
|---|---|
| Pull request | `ci.yml`: `gofmt`, `go vet`, testes. `terraform.yml`: `fmt`, `validate` e `plan` em homolog |
| Push em `homolog` ou `production` | Compila o binário e roda `terraform apply` no ambiente da branch |

A `main` é só integração e não implanta nada. A promoção é o merge `main` → `homolog` → `production`.

### Secrets

Do **Environment** do GitHub (`homolog` e `production`):

| Secret | Valor |
|---|---|
| `JWT_PRIVATE_KEY_B64` | A chave privada RS256 em base64, **a mesma** do `JWT_PRIVATE_KEY_B64` da API no ambiente |
| `AUTHORIZER_TEST_CUSTOMER_CPF` | Em `homolog`, CPF sintético de cliente ativo para o smoke test pós-reconciliação do Gateway |

Em `homolog`, os workflows usam os secrets Organization `HOMOLOG_AWS_ACCESS_KEY_ID`,
`HOMOLOG_AWS_SECRET_ACCESS_KEY` e `HOMOLOG_AWS_SESSION_TOKEN`, restritos aos quatro repositórios.
Em `production`, continuam usando `AWS_*` do Environment. `AWS_REGION` e `TF_STATE_BUCKET` vêm das
variables da Organization; variables de Environment com o mesmo nome têm precedência. Pull requests
não recebem os secrets do Environment; o `plan` usa valores de marcação e mostra só a forma dos recursos.

> Com chave ou issuer diferentes dos da API, a função emite tokens que ela recusa com `401`.

## Pendências

- Link do Swagger/Postman da API e do deploy ativo.


## Observabilidade

Os logs JSON correlacionam `requestId` e `awsRequestId` sem registrar CPF ou ID do cliente. O Authorizer não usa banco nem chamadas externas. A exportação OpenTelemetry para o collector no EKS é opcional e permanece desligada até validar DNS, rota e conectividade privada; quando habilitada, usa gRPC TCP/4317 e restrição de security group.
