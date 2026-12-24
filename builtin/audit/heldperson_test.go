package audit

import (
	"slices"
	"testing"
)

// What a person's own command holds, in rules and hooks of the kind people have.
func TestACredentialInAPersonsOwnCommandIsFound(t *testing.T) {
	for line, want := range afterFlags {
		line := filled(line)
		if got := whatIsHeld(ofPerson.words("svc", commandWords([]string{"-c", line}))); !slices.Equal(got, []string{want}) {
			t.Errorf("%s\n holds %q, want %q", line, got, want)
		}
	}
	for line, want := range map[string]string{
		`PGPASSWORD=$SECRET psql -h db.example.com *`:                     "PGPASSWORD",
		`PGPASSWORD='$SECRET' psql *`:                                     "PGPASSWORD",
		`PGPASSWORD=hunter2 psql *`:                                       "PGPASSWORD",
		`MYSQL_PWD=$SECRET mysql *`:                                       "MYSQL_PWD",
		`export ANTHROPIC_API_KEY=$SECRET`:                                "ANTHROPIC_API_KEY",
		`STRIPE_KEY=$SECRET npm test`:                                     "STRIPE_KEY",
		`GH_TOKEN=$SHAPED gh pr list *`:                                   "GH_TOKEN",
		`JWT_SECRET=$SECRET npm run dev`:                                  "JWT_SECRET",
		`curl -H "Authorization: Bearer $SECRET" *`:                       "the header Authorization",
		`curl -s -H 'PRIVATE-TOKEN: $SECRET' https://gitlab.com/*`:        "the header PRIVATE-TOKEN",
		`curl -H 'Cookie: theme=dark; session=$SECRET' h`:                 "the header Cookie",
		`curl --header="Cookie: theme=dark; session=$SECRET" h`:           "the header Cookie",
		`helm upgrade app ./chart --set db.pass=$SECRET`:                  "db.pass",
		`http GET h.example Authorization:"Bearer $SECRET"`:               "the header Authorization",
		`curl -u admin:$SECRET https://h/*`:                               "the password after -u",
		`curl "https://h.example/v1?api_key=$SECRET&q=1"`:                 "api_key in a URL",
		`curl "https://maps.example.com/?key=$SECRET"`:                    "key in a URL",
		`curl https://api.telegram.org/$SHAPED/getMe`:                     "a token in a URL",
		`git clone https://me:$SECRET@git.example.com/a/b.git`:            "a password in a URL",
		`DATABASE_URL=postgres://app:$SECRET@db.example/app ./x`:          "a password in a URL",
		`vault login $SHAPED`:                                             "a token",
		`kubectl --token $SECRET get pods *`:                              "--token",
		`kubectl create secret generic a --from-literal=password=$SECRET`: "password",
		`az storage blob list --account-key $SECRET`:                      "--account-key",
		`echo 'API_KEY=$SECRET' >> app.conf`:                              "API_KEY",
		`terraform plan -var db_password=foo123bar7`:                      "db_password",
		`curl -d '{"password":"Tr0ub4dor&3"}' h`:                          "password in JSON",
		`openssl rsa -passin pass:$SECRET -in k`:                          "-passin",
		`API_KEY_V2=$SECRET ./x`:                                          "API_KEY_V2",
		`APP_PASSWORD_PROD=$SECRET ./x`:                                   "APP_PASSWORD_PROD",
		`SECRET_KEY_BASE=$SECRET rails s`:                                 "SECRET_KEY_BASE",
		`JWT=$SECRET ./x`:                                                 "JWT",
		`PASS=$SECRET ./x`:                                                "PASS",
		`GITHUB_PAT=$SECRET ./x`:                                          "GITHUB_PAT",
		`BASIC_AUTH=me:$SECRET ./x`:                                       "BASIC_AUTH",
		`AWS_BEARER_TOKEN_BEDROCK=$SECRET ./x`:                            "AWS_BEARER_TOKEN_BEDROCK",
		`HTTPS_PROXY=me:$SECRET@proxy.example:3128 ./x`:                   "a password in a connection string",
		`x --headers '{"Authorization":"Bearer $SECRET"}'`:                "Authorization in JSON",
		`curl -H "x-honeycomb-team: $SECRET" h`:                           "the header x-honeycomb-team",
		`SLACK_WEBHOOK_URL=` + webhook("slack") + ` ./x`:                  "a token in a URL",
		`curl -d '{"text":"hi"}' ` + webhook("discord"):                   "a token in a URL",
		`curl "` + webhook("telegram") + `/sendMessage?text=hi"`:          "a token in a URL",
		`curl -d @m.json ` + webhook("teams"):                             "a token in a URL",
		`curl "https://h.example/workflows/a?sp=run&sig=$SECRET"`:         "sig in a URL",
	} {
		line := filled(line)
		got := ofPerson.words("svc", commandWords([]string{"-c", line}))
		if !slices.Equal(whatIsHeld(got), []string{want}) {
			t.Errorf("%s\n holds %q, want %q", line, whatIsHeld(got), want)
		}
	}
}

// And what it does not: a name for one that has a word in it, a place where one is kept,
// or something that only sounds like it. A finding on any of these would be the end of
// anybody's trust in the rest.
func TestWhatOnlySoundsLikeACredentialInAPersonsOwnCommandIsNone(t *testing.T) {
	for _, line := range []string{
		// Rules people have.
		`Bash(PGPASSWORD=postgres:*)`, `PGPASSWORD=postgres:*`, `Bash(PGPASSWORD=postgres* psql)`,
		`kubectl get secret *`, `git log --author=x`, `export TOKEN=$(rta kv get x)`, `docker login --password-stdin *`,
		`npm run test:auth`, `API_KEY= make test`, `curl -u "$USER:$PASS" *`, `MONKEY=1 ./run`, `TOKEN=$TOKEN ./x`,
		`TOKEN=test go test ./...`, `TOKEN="$token" ./x`, `TOKEN=${TOKEN:?not set} ./x`, `TOKEN=${1} ./x`, "TOKEN=`pass show x` ./x",
		`npm run auth:test`, `php artisan key:generate`, `pnpm session:clear 2>&1`, `docker pull registry/token:v12`,
		`git commit -m "auth: fix the refresh"`, `git commit -m "token: v2 of 3"`, `git commit -m "api-key: rotated every 30 days"`,
		`gh auth status --show-token`, `gh auth token`, `gh secret set API_KEY`, `gh secret list --repo a/b`,
		`docker build --secret id=npmrc,src=/tmp/$SECRET .`, `gcloud secrets versions access latest --secret=prod-db-password-v2`,
		`aws secretsmanager get-secret-value --secret-id prod/db/password1`, `aws s3api get-object --bucket b --key logs/2026/12/24.json`,
		`aws dynamodb get-item --table t --key '{"id": {"S": "$SECRET"}}'`, `sort --key 2,2n`, `sort --key=2`,
		`openssl req -new -key server1.key`, `openssl x509 -passin env:PW1 -in a`, `openssl x509 -passin file:/x/1 -in a`,
		`openssl pkcs12 -export -passout pass: -in a`, `openssl rsa -passin pass:password -in k`, `CLIENT_KEY=certs/client1.pem ./x`,
		`gpg --default-key 0x1234ABCD5678EF901234`, `cosign verify --key cosign2.pub image`, `gh cache delete --cache-key linux-$SECRET`,
		`mongodump --authenticationDatabase admin1`, `psql --no-password app1`, `curl --anyauth https://h/1`,
		`TOKENIZERS_PARALLELISM=false python x.py`, `TOKENIZER=cl100k_base python x.py`, `MAX_TOKENS=4096 ./x`, `MAX_TOKENS=4k ./x`,
		`OAUTH_CLIENT_ID=$SECRET ./x`, `SECRET_NAME=db1 ./x`, `AUTH_ENABLED=false ./x`, `KEY=a1b2c3 ./x`, `SSH_KEY=~/.ssh/id1 ./x`,
		`KEY=$SECRET ./x`, `x --key $SECRET`, `API_TOKEN=v1-$ID-$ENV ./x`, `API_TOKEN=v2 ./x`, `curl -H "X-Token: a1b2c3" h`,
		`CACHE_KEY=linux-$SECRET ./x`, `SSH_AUTH_SOCK=/tmp/a1 ssh-add -l`, `GOOGLE_APPLICATION_CREDENTIALS=/x/key1.json ./x`,
		`curl -H "Accept: application/json" *`, `curl -H "Authorization: Bearer $TOKEN" *`, `curl -H "Authorization: Bearer *" *`,
		`curl -H "Authorization: Bearer test" localhost:3000`, `curl -H "Idempotency-Key: $SECRET" *`, `curl -H 'X-Session-Id: a1b2c3' h`,
		`curl -H "Sec-WebSocket-Key: $SECRET==" h`, `curl "http://localhost:3000/api?key=1&page_token=$SECRET"`, `curl "https://h/?token=test"`,
		`curl -d '{"token": "test", "tokenizer": "gpt2x"}' h`, `curl -d "grant_type=password&scope=a1" h`, `curl -d '{"password":"'"$PW"'"}' h`,
		`curl https://$USER:$PASS@h/`, `PGPASSWORD=* psql *`, `PGPASSWORD=$PGPASSWORD psql *`, `sshpass -p "$PW" ssh h`, `mysql -p* app`,
		`PGPASSWORD=postgres psql -h localhost *`, `PGPASSWORD=password psql *`, `POSTGRES_PASSWORD=changeme docker compose up`, `mysql -uroot -proot app`,
		`DATABASE_URL=postgres://postgres:postgres@localhost:5432/test npm test`, `ANTHROPIC_API_KEY=your-api-key-here ./x`, `API_KEY=<your-key-1234567> ./x`,
		`kubectl --token-file /x/1 get pods`, `kubeadm join --discovery-token-ca-cert-hash sha256:$SECRET`,
		`grep -rn "password=" src`, `rg "Authorization: Bearer"`, `grep -r "api_key" .`, `sed -i 's/token=.*/token=/' x`,
		`kubectl get secret a -o jsonpath='{.data.password}'`, `jq -r .token`, `vault kv get -field=token1 secret/a`, `echo "secret: done in 3 steps"`,
		`claude --session-id 1b2c3d4e-aaaa-bbbb-cccc-1234567890ab`, `rta kv exec API_TOKEN=api-token-1 -- ./x`, `rta kv headers 'Authorization: Bearer {api-token-1}'`,
		`curl -d '{"email":"a@b.c","password":"Password123!"}' http://localhost:3000/login`, `docker run -e POSTGRES_PASSWORD=mysecretpassword postgres`,
		`docker run -e MYSQL_ROOT_PASSWORD=my-secret-pw mysql`, `SECRET_KEY=test123456 ./manage.py test`, `JWT_SECRET=testsecret123 npm test`,
		`API_KEY=dummy-key-1234 ./x`, `SECRET_KEY_BASE=dummy12345 rake assets:precompile`, `curl -u elastic` + `:changeme h`, `curl -u admin` + `:admin123 h`,
		`DATABASE_URL=postgres://app:app@localhost/app ./x`, `MINIO_ROOT_PASSWORD=minioadmin ./x`, `jq '{token: .access_token1}' x`,
		`ssh -i ~/.ssh/id_ed25519 me@h1`, `terraform apply -var="token=$TOKEN"`, `yq '.auth.password = "abc1"' x`, `node -e "console.log(process.env.API_TOKEN1)"`,
		`python3 -c "print(d['token1'])"`, `az keyvault secret show --name db-password1 --vault-name kv1`, `aws s3 presign s3://b/k1 --expires-in 60`,
		`git commit -m "$(cat <<'EOF'` + "\nfix(auth): the token's refresh\n\n- password: now hashed 10 times\nEOF\n)\"",
		`gcloud secrets versions access 3 --secret=db_password_2024`, `./x --token GITHUB_TOKEN_V2`, `./x --api-key OPENAI_API_KEY_2`, `rg "Authorization: Bearer [A-Za-z0-9]+" .`,
		`NEXT_PUBLIC_API_KEY=$SECRET npm run build`, `VITE_API_KEY=$SECRET vite build`, `REACT_APP_AUTH_TOKEN=$SECRET ./x`,
		`EXPO_PUBLIC_API_KEY=$SECRET ./x`, `PGPASSWORD=keycloak psql *`, `x --sig $SECRET`, `curl "https://h/?sig=1"`, `PASS=1 ./x`, `API_KEY_ID_V2=$SECRET ./x`,
		`curl https://hooks.slack.com/services/$A/$B/$C`, `curl https://discord.com/api/webhooks/123456789012345678/$TOKEN`,
		`STRIPE_KEY=pk_live_$SECRET ./x`, `POSTHOG_API_KEY=phc_$SECRET ./x`, `GPG_KEY=$SECRET ./sign`, `gpg --recv-key $SECRET`,
		`x --foreign-key=user_id_12345678`, `ENCRYPTION_KEY=00000000000000000000000000000000 npm test`, `SECRET_KEY=django-insecure-$SECRET ./manage.py`, `API_KEY=unused123 ./x`,
		`API_TOKEN=${API_TOKEN:-test} ./x`, `API_KEY=not-needed-1 ./x`, `docker run -e "SA_PASSWORD=P@ssw0rd" x`, `docker run -e 'MSSQL_SA_PASSWORD=yourStrong(!)Password' x`, `API_KEY=keychain:x1 ./x`, `BASIC_AUTH=me:$PW ./x`, `HTTPS_PROXY=me:$PW@proxy:3128 ./x`,
		`rsync me@h:/x/a1 me@b:22`, `scp a:b@c:1 .`, `x --headers '{"X-Team-Key-Id":"a1"}'`,
		`echo "$SLACK_WEBHOOK_URL"`, `open https://hooks.slack.com/services/`, `git log --format="%h pass: %s" # it's fine`,
	} {
		if got := ofPerson.words("svc", commandWords([]string{"-c", asRule(filled(line))})); len(got) > 0 {
			t.Errorf("%s\n is said to hold %q", line, whatIsHeld(got))
		}
	}
}
