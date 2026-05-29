<!DOCTYPE html>
<html lang="${(locale.currentLanguageTag)!'ru'}">
<head>
    <meta charset="utf-8">
    <meta name="viewport" content="width=device-width, initial-scale=1, shrink-to-fit=no">
    <title>GrabIt — Восстановление пароля</title>
    <link rel="stylesheet" href="${url.resourcesPath}/css/grabit.css">
</head>
<body>
<div class="page-wrap">

    <div class="brand">
        <span class="brand-name">GrabIt</span>
    </div>

    <div class="card">
        <div class="card-title">Восстановление пароля</div>

        <#if message?has_content>
            <div class="alert alert-${message.type}">${message.summary}</div>
        </#if>

        <p class="hint">
            Введите email вашего аккаунта — мы отправим ссылку для сброса пароля.
        </p>

        <form id="kc-reset-password-form" action="${url.loginAction}" method="post" class="form">
            <div class="form-group">
                <label class="form-label" for="username">Email</label>
                <input id="username" name="username" type="text"
                       class="form-input"
                       value="${(login.username!'')}"
                       autocomplete="email"
                       autofocus />
            </div>
            <button type="submit" class="btn-primary">Отправить ссылку</button>
        </form>

        <div class="card-footer">
            <a href="${url.loginUrl}" class="link">← Вернуться к входу</a>
        </div>
    </div>

</div>
</body>
</html>