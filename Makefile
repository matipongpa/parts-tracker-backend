NAMESPACE   ?= part-tracker 
IMAGE       ?= part-tracker:1.2
SECRET_NAME ?= part-tracker-env
# KEY=value lines: JWT_SECRET, DB_URL, REGISTER_INVITE_CODE, ... (gitignored, see k8s/secret.example.yaml)
SECRET_ENV  ?= k8s/secret.env

.PHONY: image push secret apply deploy

image:
	docker build -t $(IMAGE) .

# Only needed when the cluster pulls from a registry (IMAGE must then include the registry path).
push:
	docker push $(IMAGE)

# Idempotent: re-running updates the Secret. Restart the pod afterwards to pick up changes.
secret:
	@test -f $(SECRET_ENV) || { echo "missing $(SECRET_ENV)"; exit 1; }
	kubectl create secret generic $(SECRET_NAME) -n $(NAMESPACE) \
		--from-env-file=$(SECRET_ENV) --dry-run=client -o yaml | kubectl apply -n $(NAMESPACE) -f -

# Render with kustomize, swap in $(IMAGE), apply.
apply:
	kubectl kustomize k8s | sed 's#image: part-tracker:1.1#image: $(IMAGE)#' | kubectl apply -n $(NAMESPACE) -f -
	kubectl rollout status deploy/part-tracker-backend -n $(NAMESPACE)

deploy: image secret apply
