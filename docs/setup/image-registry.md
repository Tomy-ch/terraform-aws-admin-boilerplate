# image-registry runbook

## 1. Overview

The dev, stg, and prd workload roots call `image-registry`, and the CI apply creates the repository and the push role ([`usecases/image-registry/README.md`](../../usecases/image-registry/README.md)). The push role's trust condition looks only as far as the name of the environment `<env>-publish` in the triggering repository (`Tomy-ch/go-boilerplate`). Therefore a person sets up the environment protection in the triggering repository ([ADR-0602](../adr/0602-bootstrap-and-ci-authentication.md) decision 19).

| Performed by | Responsibility |
| --- | --- |
| The administrator of the triggering repository | Creating and protecting the three environments |
| The administrator of this repository | Merging the Pull Request that makes the env root call image-registry, and passing values to the triggering side after the apply |

Create the environments before merging the first promotion Pull Request that contains the change calling image-registry. If the push role exists first, an environment with the name the triggering workflow names can be created without protection.

## 2. State after setup

The triggering repository has three environments: `dev-publish`, `stg-publish`, and `prd-publish`. Each one satisfies the following.

- The owner (user ID 182787471) is in required reviewers
- The deployment branch policy is limited to protected branches (`protected_branches` is `true`, `custom_branch_policies` is `false`)
- The branch used for push is actually protected

## 3. Procedure

### 3.0 Confirm the shape of the triggering side's OIDC `sub`

The push role's trust condition accepts only a `sub` in the immutable format, which contains the owner and repository IDs ([image-registry/ADR-0101](../../usecases/image-registry/docs/adr/0101-publisher-trust.md)).

```bash
gh api repos/Tomy-ch/go-boilerplate/actions/oidc/customization/sub
```

`use_immutable_subject` must be `true`, and `sub_claim_prefix` must be `repo:Tomy-ch@182787471/go-boilerplate@1012007660`. If not, do not proceed.

### 3.1 Confirm from the list whether each environment exists

Confirm that the list can be read, and tell whether each of the three names exists by whether the name is in the list. Do not use the per-name get (`GET .../environments/<name>`) to decide existence, because GitHub's REST documentation does not state the status code it returns when the environment is absent.

```sh
names=$(gh api --paginate repos/Tomy-ch/go-boilerplate/environments --jq '.environments[].name') && for e in dev stg prd; do printf '%s\n' "$names" | grep -qx "$e-publish" && echo "$e-publish: 在る" || echo "$e-publish: 無い"; done
```

- If reading the list (`gh api`) fails, it stops without printing anything. Fix the permission or the connection and read again
- `無い`: create it in 3.2
- `在る`: do not PUT it in 3.2. In 3.3, read its current reviewers and deployment branch policy, confirm there is no weakening difference, and then handle only that name separately

### 3.2 Create only the absent names, one at a time

Replace `<name>` with `dev-publish` or the like, and run one at a time. If one fails partway, stop and read again from 3.1.

```sh
gh api -X PUT "repos/Tomy-ch/go-boilerplate/environments/<名前>" --input - <<'JSON'
{"reviewers":[{"type":"User","id":182787471}],"prevent_self_review":false,"deployment_branch_policy":{"protected_branches":true,"custom_branch_policies":false}}
JSON
```

- Set `protected_branches` and `custom_branch_policies` to opposite values. Equal values are rejected with 422 (GitHub REST "Create or update an environment")
- `prevent_self_review` is `false` because the owner is the only reviewer. With `true`, nobody can approve a push the owner started

### 3.3 Confirm the protection

For each of the three names, read the reviewers and the deployment branch policy.

```sh
for e in dev stg prd; do gh api "repos/Tomy-ch/go-boilerplate/environments/$e-publish" --jq "{name, reviewers: [.protection_rules[] | select(.reviewers) | .reviewers[].reviewer.id], branch: .deployment_branch_policy}"; done
```

- `reviewers` must be `[182787471]`
- `branch` must be `{"protected_branches":true,"custom_branch_policies":false}`. `null` means every branch can enter, so fix it

Confirm that the branch used for push is protected. If it is not protected, no branch can enter the environment.

```sh
gh api repos/Tomy-ch/go-boilerplate/branches/<push に使うブランチ> --jq .protected
```

It must be `true`.

### 3.4 After the apply, pass values to the triggering side

After the env workload root is applied, pass the following two values to the triggering workflow's configuration for each env.

- `image_registry_repositories["app"].url` (the push destination)
- `image_registry_publisher_role_arns["app"]` (the role to assume)

Both are determined by the naming rule: `<account-id>.dkr.ecr.ap-northeast-1.amazonaws.com/tabp-<env>/app` and `arn:aws:iam::<account-id>:role/tabp-<env>-ecr-publish-app`.
