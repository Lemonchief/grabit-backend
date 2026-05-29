<!DOCTYPE html>
<html lang="${(locale.currentLanguageTag)!'ru'}">
<head>
    <meta charset="utf-8">
    <meta name="viewport" content="width=device-width, initial-scale=1, shrink-to-fit=no">
    <title>GrabIt — Новый пароль</title>
    <link rel="stylesheet" href="${url.resourcesPath}/css/grabit.css">
</head>
<body>
<div class="page-wrap">

    <div class="brand">
        <span class="brand-name">GrabIt</span>
    </div>

    <div class="card">
        <div class="card-title">Новый пароль</div>

        <#if message?has_content>
            <div class="alert alert-${message.type}">${message.summary}</div>
        </#if>

        <form id="kc-passwd-update-form" action="${url.loginAction}" method="post" class="form">

            <div class="form-group">
                <label class="form-label" for="password-new">Новый пароль</label>
                <input id="password-new" name="password-new" type="password"
                       class="form-input"
                       autocomplete="new-password"
                       autofocus />
            </div>

            <div class="form-group">
                <label class="form-label" for="password-confirm">Подтвердите пароль</label>
                <input id="password-confirm" name="password-confirm" type="password"
                       class="form-input"
                       autocomplete="new-password" />
            </div>

            <button type="submit" class="btn-primary">Сохранить пароль</button>

            <#if isAppInitiatedAction??>
                <button type="submit" class="btn-secondary" name="cancel-aia" value="true">Отмена</button>
            </#if>
        </form>
    </div>

</div>
</body>
</html>